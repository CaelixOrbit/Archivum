package database

import (
	"errors"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgquery "github.com/wasilibs/go-pgquery"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
)

var (
	ErrInvalidQuery = errors.New("查询或参数无效")
	ErrForbidden    = errors.New("查询超出允许范围")
)

// 只接受解析器识别的内置名称。执行时 search_path 不包含 public。
var functions = allowedNames(`
	count sum avg min max bool_and bool_or string_agg array_agg
	lower upper length char_length octet_length concat concat_ws substr substring
	btrim ltrim rtrim replace split_part strpos starts_with
	abs ceil ceiling floor round trunc mod power sqrt
	now date_part date_trunc extract to_char
	json_agg jsonb_agg json_build_object jsonb_build_object jsonb_build_array
	jsonb_typeof jsonb_array_length jsonb_extract_path jsonb_extract_path_text to_jsonb
	row_number rank dense_rank lag lead first_value last_value
`)

var types = allowedNames(`
	text varchar bpchar bool int2 int4 int8 numeric float4 float8 uuid
	date timestamp timestamptz interval json jsonb
`)

var operators = allowedNames(`
	= <> < > <= >= + - * / % || ~~ !~~ ~~* !~~* -> ->> #> #>> @> <@ ? ?| ?&
`)

func allowedNames(names string) map[string]bool {
	set := make(map[string]bool)
	for _, name := range strings.Fields(names) {
		set[name] = true
	}
	return set
}

func builtin(names []*pg.Node, allowed map[string]bool) bool {
	if len(names) == 2 && names[0].GetString_().GetSval() == "pg_catalog" {
		names = names[1:]
	}
	return len(names) == 1 && allowed[names[0].GetString_().GetSval()]
}

// 只允许本层及外层已定义的 CTE。定义体不能引用自身或排在它之后的 CTE。
func visibleCTE(path protopath.Values, name string) bool {
	var current *pg.CommonTableExpr
	for i := path.Len() - 1; i >= 0; i-- {
		msg, ok := path.Values[i].Interface().(protoreflect.Message)
		if !ok {
			continue
		}
		switch n := msg.Interface().(type) {
		case *pg.CommonTableExpr:
			current = n
		case *pg.SelectStmt:
			for _, item := range n.WithClause.GetCtes() {
				cte := item.GetCommonTableExpr()
				if cte == current {
					break
				}
				if cte.Ctename == name {
					return true
				}
			}
			current = nil
		}
	}
	return false
}

// 遍历整个语法树，包括嵌套查询、集合运算、函数参数、窗口和 CTE。
// 未列出的语法节点一律拒绝，原始 SQL 不直接送往数据库。
func compileQuery(sql string, relations []Relation) (string, error) {
	if strings.IndexByte(sql, 0) >= 0 {
		return "", ErrInvalidQuery
	}
	tree, err := pgquery.Parse(sql)
	if err != nil || len(tree.Stmts) == 0 {
		return "", ErrInvalidQuery
	}
	if len(tree.Stmts) != 1 || tree.Stmts[0].Stmt.GetSelectStmt() == nil {
		return "", ErrForbidden
	}
	visible := make(map[string]bool)
	for _, r := range relations {
		visible[r.Name] = querySources[r.Name] != ""
	}
	used := make(map[string]bool)
	check := func(path protopath.Values) error {
		msg, ok := path.Index(-1).Value.Interface().(protoreflect.Message)
		if !ok {
			return nil
		}
		switch n := msg.Interface().(type) {
		case *pg.SelectStmt:
			if n.IntoClause != nil || len(n.LockingClause) != 0 || n.WithClause.GetRecursive() {
				return ErrForbidden
			}
		case *pg.CommonTableExpr:
			if n.Ctequery.GetSelectStmt() == nil || querySources[n.Ctename] != "" {
				return ErrForbidden
			}
		case *pg.RangeVar:
			if n.Catalogname != "" || n.Schemaname != "" || !n.Inh {
				return ErrForbidden
			}
			if visible[n.Relname] {
				used[n.Relname] = true
			} else if !visibleCTE(path, n.Relname) {
				return ErrForbidden
			}
		case *pg.FuncCall:
			if !builtin(n.Funcname, functions) {
				return ErrForbidden
			}
		case *pg.TypeName:
			if n.Setof || n.PctType || !builtin(n.Names, types) {
				return ErrForbidden
			}
		case *pg.A_Expr:
			switch n.Kind {
			case pg.A_Expr_Kind_AEXPR_BETWEEN, pg.A_Expr_Kind_AEXPR_NOT_BETWEEN,
				pg.A_Expr_Kind_AEXPR_BETWEEN_SYM, pg.A_Expr_Kind_AEXPR_NOT_BETWEEN_SYM:
			default:
				if len(n.Name) != 1 || !builtin(n.Name, operators) {
					return ErrForbidden
				}
			}
		case *pg.SubLink:
			if len(n.OperName) > 0 && (len(n.OperName) != 1 || !builtin(n.OperName, operators)) {
				return ErrForbidden
			}
		case *pg.SortBy:
			if len(n.UseOp) != 0 {
				return ErrForbidden
			}
		case *pg.SQLValueFunction:
			if n.Op != pg.SQLValueFunctionOp_SVFOP_CURRENT_DATE && n.Op != pg.SQLValueFunctionOp_SVFOP_CURRENT_TIMESTAMP {
				return ErrForbidden
			}
		case *pg.ColumnRef:
			if len(n.Fields) > 2 {
				return ErrForbidden
			}
		case *pg.Node, *pg.ResTarget, *pg.WithClause, *pg.RangeSubselect, *pg.Alias, *pg.JoinExpr,
			*pg.List, *pg.A_Star, *pg.A_Const, *pg.Integer, *pg.Float, *pg.String, *pg.Boolean,
			*pg.ParamRef, *pg.BoolExpr, *pg.NullTest, *pg.BooleanTest, *pg.TypeCast, *pg.WindowDef,
			*pg.CaseExpr, *pg.CaseWhen, *pg.CoalesceExpr, *pg.MinMaxExpr, *pg.A_ArrayExpr,
			*pg.A_Indirection, *pg.A_Indices, *pg.RowExpr, *pg.GroupingSet:
		default:
			return ErrForbidden
		}
		return nil
	}
	if err := protorange.Range(tree.Stmts[0].Stmt.ProtoReflect(), check); err != nil {
		return "", err
	}
	canonical, err := pgquery.Deparse(tree)
	if err != nil {
		return "", ErrInvalidQuery
	}
	// 重新解析还原后的语句，确保送给数据库的表达式也满足同一策略。
	parsed, err := pgquery.Parse(canonical)
	if err != nil || len(parsed.Stmts) != 1 || parsed.Stmts[0].Stmt.GetSelectStmt() == nil {
		return "", ErrInvalidQuery
	}
	clear(used)
	if err := protorange.Range(parsed.Stmts[0].Stmt.ProtoReflect(), check); err != nil {
		return "", err
	}
	return scopedQuery(canonical, relations, used), nil
}
