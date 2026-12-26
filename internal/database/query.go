package database

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrQueryTimeout = errors.New("查询超时")

type QueryResult struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// QuerySQL 只执行一条经语法树检查和数据范围过滤的只读查询。
func QuerySQL(ctx context.Context, pool *pgxpool.Pool, sql string, params []any) (QueryResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	relations, err := Relations(ctx, pool, nil)
	if err != nil {
		return QueryResult{}, queryError(ctx, err)
	}
	query, err := compileQuery(sql, relations)
	if err != nil {
		return QueryResult{}, err
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return QueryResult{}, queryError(ctx, err)
	}
	defer tx.Rollback(ctx)

	// 所有设置限于本次事务。只在系统目录中解析函数、类型和运算符。
	_, err = tx.Exec(ctx, `
		SET LOCAL search_path = pg_catalog, pg_temp;
		SET LOCAL standard_conforming_strings = on;
		SET LOCAL statement_timeout = '10s'`)
	if err != nil {
		return QueryResult{}, queryError(ctx, err)
	}

	// 即使没有参数也使用扩展查询协议，不允许同一请求执行多条语句。
	args := append([]any{pgx.QueryExecModeDescribeExec, pgx.QueryResultFormats{pgx.TextFormatCode}}, params...)
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return QueryResult{}, queryError(ctx, err)
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()
	result := QueryResult{Columns: make([]string, len(fields)), Rows: make([][]any, 0)}
	for i, field := range fields {
		result.Columns[i] = field.Name
	}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return QueryResult{}, queryError(ctx, err)
		}
		for i, value := range values {
			switch fields[i].DataTypeOID {
			case pgtype.JSONOID, pgtype.JSONBOID:
				// 保留 JSON 中的大整数和小数，复制行缓冲区后才能读取下一行。
				values[i] = json.RawMessage(append([]byte(nil), rows.RawValues()[i]...))
			default:
				values[i] = queryValue(value)
			}
		}
		result.Rows = append(result.Rows, values)
	}
	if err := rows.Err(); err != nil {
		return QueryResult{}, queryError(ctx, err)
	}
	return result, ctx.Err()
}

// pgx 将 UUID 解码为 16 字节数组，普通 JSON 编码会将其展开为数字列表。
func queryValue(value any) any {
	switch v := value.(type) {
	case [16]byte:
		return pgtype.UUID{Bytes: v, Valid: true}.String()
	case []any:
		for i := range v {
			v[i] = queryValue(v[i])
		}
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return strconv.FormatFloat(v, 'g', -1, 64)
		}
	}
	return value
}

func queryError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrQueryTimeout
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "57014":
			return ErrQueryTimeout
		case "42501", "25006":
			return ErrForbidden
		}
	}
	return ErrInvalidQuery
}
