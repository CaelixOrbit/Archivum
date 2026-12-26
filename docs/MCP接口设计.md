# Archivum MCP 接口设计

## 1. 接口概览

外部 Agent 通过 MCP 查询 Archivum 中的数据、提交变更和检索相关文本。

| 工具 | 用途 |
| --- | --- |
| [`get_schema`](#31-get_schema) | 获取可查询的名称、字段及关联关系 |

## 2. 通用约定

调用方式遵循 [MCP 工具规范](https://modelcontextprotocol.io/specification/latest/server/tools)。输入示例展示 `arguments`，成功返回示例展示 `structuredContent`。调用失败时先检查 `isError`，具体处理见[错误处理](#6-错误处理)。

- **数据类型**。参数表采用 JSON 类型名。大部分 ID 使用 UUID 字符串，时间使用带时区的 RFC 3339 字符串。`null` 表示无值。
- **新建与更新**。用户确认入库内容后，Agent 提交写入请求。服务分配新 ID，记录入库和修改时间。按 ID 更新时，目标不存在或已删除会返回 `not_found`，不会自动新建。
- **可选字段**。新建时 `metadata` 默认为 `{}`。更新时各工具对省略字段的处理不同，详见对应参数表。仅在明确允许时传入 `null`。
- **软删除**。常规查询和语义检索隐藏已删除的数据及其历史和分块。引用双方都有效时，关联才可见。原件被删除后，来源仍可见，关联的 `document_id` 暂时返回 `null`。回收站摘要提供 `type`、`id`、`title` 和 `deleted_at`，文件以原文件名作为标题。

数据管理规则见[总体设计](总体设计.md)，字段和约束见[数据库表定义](数据库表定义.md)。

## 3. 数据查询

### 3.1 get_schema

获取数据库表结构。不传参数时返回所有可查询的表名及用途，指定表名时返回该表的字段定义、取值约束及外键关联关系。当不确定数据库结构或需要进行多表关联查询时，可先调用此工具。

#### 输入参数

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `name` | string | 否 | 	省略时返回可查询对象目录，传入目录中的表名或视图名时返回详情。名称不存在或未公开时返回 `not_found` |

#### 返回参数

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `relations` | array | 仅目录模式返回，列出所有可查询的表或视图 |
| `relations[].name` | string | SQL 中可使用的表名或视图名 |
| `relations[].description` | string | 该表或视图的数据用途 |
| `name` | string | 仅详情模式返回，当前表名或视图名 |
| `description` | string | 仅详情模式返回，该表或视图的数据用途 |
| `columns` | array | 仅详情模式返回，字段定义列表 |
| `columns[].name` | string | 字段名 |
| `columns[].type` | string | 数据库字段类型 |
| `columns[].description` | string | 字段含义 |
| `columns[].nullable` | boolean | 是否允许为 `null` |
| `columns[].enum` | array | 仅枚举字段返回，列出可选值 |
| `links` | array | 仅详情模式返回，关联关系列表，无关联时为 `[]` |
| `links[].from_relation` | string | 引用方的表名或视图名 |
| `links[].from_column` | string | 引用方字段名 |
| `links[].to_relation` | string | 被引用方的表名或视图名 |
| `links[].to_column` | string | 被引用方字段名 |

#### 输入示例（目录）

```json
{}
```

#### 返回示例（目录）

```json
{
  "relations": [
    {"name": "documents", "description": "归档的原始文件信息及其解析正文"},
    {"name": "knowledge", "description": "可编辑的文本知识正文"},
    {"name": "knowledge_versions", "description": "文本知识的历史版本完整快照"},
    {"name": "records", "description": "结构化记录"},
    {"name": "sources", "description": "知识和结构化记录的来源"},
    {"name": "knowledge_sources", "description": "知识与来源的引用关系"},
    {"name": "record_sources", "description": "结构化记录与来源的引用关系"},
    {"name": "chunks", "description": "知识和文件的检索分块"}
  ]
}
```

#### 输入示例（详情）

```json
{"name": "knowledge_sources"}
```

#### 返回示例（详情）

```json
{
  "name": "knowledge_sources",
  "description": "知识与来源的引用关系",
  "columns": [
    {"name": "knowledge_id", "type": "uuid", "description": "知识 ID", "nullable": false},
    {"name": "source_id", "type": "uuid", "description": "来源 ID", "nullable": false},
    {"name": "locator", "type": "text", "description": "页码、章节或段落等引用位置", "nullable": true},
    {"name": "note", "type": "text", "description": "引用说明", "nullable": true}
  ],
  "links": [
    {
      "from_relation": "knowledge_sources",
      "from_column": "knowledge_id",
      "to_relation": "knowledge",
      "to_column": "id"
    },
    {
      "from_relation": "knowledge_sources",
      "from_column": "source_id",
      "to_relation": "sources",
      "to_column": "id"
    }
  ]
}
```
