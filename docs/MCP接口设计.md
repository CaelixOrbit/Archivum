# Archivum MCP 接口设计

## 1. 接口概览

外部 Agent 通过 MCP 查询 Archivum 中的数据、提交变更和检索相关文本。

| 工具                                                     | 用途                                         |
| -------------------------------------------------------- | -------------------------------------------- |
| [`get_schema`](#31-get_schema)                           | 获取可查询的名称、字段及关联关系             |
| [`query_sql`](#32-query_sql)                             | 执行只读查询，读取正文、历史版本或回收站摘要 |
| [`save_knowledge`](#41-save_knowledge)                   | 新建知识或修改已有知识                       |
| [`import_document`](#42-import_document)                 | 导入原始文件，可同时提交解析正文             |
| [`index_document`](#43-index_document)                   | 登记或刷新外部文件索引，可同时提交解析正文   |
| [`update_document`](#44-update_document)                 | 更新文件解析正文及元数据                     |
| [`save_source`](#45-save_source)                         | 新建或修改来源                               |
| [`manage_knowledge_source`](#46-manage_knowledge_source) | 建立、更新或解除知识对来源的引用             |
| [`manage_source_document`](#47-manage_source_document)   | 建立、更新或解除来源与文件的关联             |
| [`delete`](#48-delete)                                   | 将知识、文件或来源移入回收站                 |
| [`restore`](#49-restore)                                 | 从回收站恢复数据                             |
| [`rollback`](#410-rollback)                              | 用知识的历史快照生成新版本                   |
| [`review`](#411-review)                                  | 记录用户对知识或文件原件的审阅确认           |
| [`search_semantic`](#51-search_semantic)                 | 按含义查找知识或文件中的相关片段             |
| [`search_keyword`](#52-search_keyword)                   | 按关键词检索知识正文和文件解析正文           |

## 2. 通用约定

调用方式遵循 [MCP 工具规范](https://modelcontextprotocol.io/specification/latest/server/tools)。输入示例展示 `arguments`，成功返回示例展示 `structuredContent`。调用失败时先检查 `isError`，具体处理见[错误处理](#6-错误处理)。

- **数据类型**。参数表采用 JSON 类型名。大部分 ID 使用 UUID 字符串，时间使用带时区的 RFC 3339 字符串。`null` 表示无值。
- **新建与更新**。用户确认入库内容后，Agent 提交写入请求。服务分配新 ID，记录入库和修改时间。按 ID 更新时，目标不存在或已删除会返回 `not_found`，不会自动新建。
- **可选字段**。新建时 `metadata` 默认为 `{}`。更新时各工具对省略字段的处理不同，详见对应参数表。仅在明确允许时传入 `null`。
- **文件类型**。`documents.storage_type` 区分归档文件（`archived`）和外部文件（`external`）。前者由 `import_document` 保存只读文件，`storage_path` 为归档相对路径。后者由 `index_document` 登记，`storage_path` 为绝对路径。两类文件均可关联来源，关键词和语义检索使用已提交的解析正文。
- **文件解析正文**。`import_document`、`index_document` 和 `update_document` 支持直接传入 `content` 或通过 `content_path` 读取正文文件，二者互斥。提交正文时须同时提供 `content_format`，未提交时三项均省略。服务只读取正文文件，不保存其路径，不另行归档。空文件按空字符串保存，非 UTF-8 或含 NUL 的文件返回 `invalid_argument`。
- **软删除**。常规查询、关键词检索和语义检索隐藏已删除的数据及其历史版本和分块。`knowledge_sources` 和 `source_documents` 仅显示双方均有效的关联。删除文件记录后，来源及其知识引用仍可见。
- **回收站**。通过 `query_sql` 查询 `trash` 获取已删除数据的摘要，包含 `type`、`id`、`title` 和 `deleted_at`，文件记录以 `filename` 作为标题。

数据管理规则见[总体设计](总体设计.md)，字段和约束见[数据库表定义](数据库表定义.md)。

## 3. 数据查询

### 3.1 get_schema

获取数据库结构。不传参数时返回所有可查询的表名及用途，指定名称时返回对应的字段定义、取值约束及关联关系。当不确定数据库结构或需要进行多表关联查询时，可先调用此工具。

#### 输入参数

| 参数   | 类型   | 必填 | 说明                                                                               |
| ------ | ------ | ---- | ---------------------------------------------------------------------------------- |
| `name` | string | 否   | 省略时返回可查询的表目录，指定名称时返回详情。名称不存在或未公开时返回 `not_found` |

#### 返回参数

| 字段                      | 类型    | 说明                                          |
| ------------------------- | ------- | --------------------------------------------- |
| `relations`               | array   | 仅目录模式返回，列出所有可查询的表或视图      |
| `relations[].name`        | string  | SQL 中可使用的表名或视图名                    |
| `relations[].description` | string  | 该表或视图的数据用途                          |
| `name`                    | string  | 仅详情模式返回，当前表名或视图名              |
| `description`             | string  | 仅详情模式返回，该表或视图的数据用途          |
| `columns`                 | array   | 仅详情模式返回，字段定义列表                  |
| `columns[].name`          | string  | 字段名                                        |
| `columns[].type`          | string  | 数据库字段类型                                |
| `columns[].description`   | string  | 字段含义                                      |
| `columns[].nullable`      | boolean | 是否允许为 `null`                             |
| `columns[].enum`          | array   | 仅枚举字段返回，列出可选值                    |
| `links`                   | array   | 仅详情模式返回，关联关系列表，无关联时为 `[]` |
| `links[].from_relation`   | string  | 引用方的表名或视图名                          |
| `links[].from_column`     | string  | 引用方字段名                                  |
| `links[].to_relation`     | string  | 被引用方的表名或视图名                        |
| `links[].to_column`       | string  | 被引用方字段名                                |

#### 输入示例（目录）

```json
{}
```

#### 返回示例（目录）

```json
{
  "relations": [
    {"name": "documents", "description": "归档文件和外部文件的信息及其解析正文"},
    {"name": "knowledge", "description": "可编辑的文本知识正文"},
    {"name": "knowledge_versions", "description": "文本知识的历史版本完整快照"},
    {"name": "sources", "description": "知识的来源"},
    {"name": "knowledge_sources", "description": "知识与来源的引用关系"},
    {"name": "source_documents", "description": "来源与文件的关联关系"},
    {"name": "chunks", "description": "知识和文件的检索分块"},
    {"name": "trash", "description": "回收站摘要，仅供查询"}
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

### 3.2 query_sql

执行单条只读 SQL 查询，用于筛选、排序、聚合统计、读取正文、查看历史版本或浏览回收站。表名、视图名和字段名须先通过 `get_schema` 获取，仅允许访问已公开对象和只读函数。读取完整正文前，先通过 `length(content)` 查询正文长度。正文过长时，可使用 `substring()` 分段读取，或按 `chunk_index` 分批读取 `chunks` 表中的正文。查找特定内容时，优先使用关键词检索或语义检索。

#### 输入参数

| 参数     | 类型   | 必填 | 说明                                       |
| -------- | ------ | ---- | ------------------------------------------ |
| `sql`    | string | 是   | 单条只读查询，使用 `$1`、`$2` 等占位符传值 |
| `params` | array  | 否   | 按占位符顺序传入的参数值列表，默认 `[]`    |

仅允许访问已公开的数据和允许调用的函数。多条语句、事务控制和带写入副作用的调用会被拒绝。权限不足返回 `forbidden`，执行超时返回 `timeout`。

#### 返回参数

| 字段      | 类型  | 说明                                                       |
| --------- | ----- | ---------------------------------------------------------- |
| `columns` | array | 结果列名列表，顺序与查询输出一致                           |
| `rows`    | array | 结果行列表，无匹配时为 `[]`                                |
| `rows[]`  | array | 单行数据数组，顺序与 `columns` 一致，数据库空值返回 `null` |

#### 输入示例

```json
{
  "sql": "SELECT id, title, version FROM knowledge WHERE title = $1 ORDER BY id",
  "params": ["数据交换格式"]
}
```

#### 返回示例

```json
{
  "columns": ["id", "title", "version"],
  "rows": [["11111111-1111-4111-8111-111111111111", "数据交换格式", 1]]
}
```

## 4. 数据写入

### 4.1 save_knowledge

新建或修改文本知识。不提供知识 ID 时创建新知识，提供知识 ID 时仅更新指定字段，未提供的字段保持原值。修改时自动保存完整历史快照并递增版本号。新建知识默认未审阅，更新后保留最近一次审阅信息。只有 `review` 可以确认当前版本。

#### 输入参数

| 参数                 | 类型   | 必填       | 说明                                                                                                 |
| -------------------- | ------ | ---------- | ---------------------------------------------------------------------------------------------------- |
| `id`                 | string | 更新时必填 | 省略时新建知识，提供时更新指定知识，目标不存在或已删除时返回 `not_found`                             |
| `title`              | string | 新建时必填 | 知识标题                                                                                             |
| `content`            | string | 新建时必填 | 完整正文，更新时整体替换原正文                                                                       |
| `content_format`     | string | 否         | 正文格式，新建时默认 `markdown`                                                                      |
| `category`           | string | 新建时必填 | 知识分类                                                                                             |
| `metadata`           | object | 否         | 完整元数据，新建时默认 `{}`，更新时整体替换用户元数据。`missing_references` 由系统维护，传入该键无效 |
| `change_description` | string | 否         | 仅更新时记录修改说明，省略时为 `null`                                                                |

更新时仅修改提供的字段，未提供的字段保持原值。至少需要提供一个待修改字段。即使传入 `metadata: {}` 清空用户元数据，系统仍保留原有的 `missing_references`。

需要筛选或统计的属性可写入 `metadata.data`，通过 `query_sql` 查询。关键词检索和语义检索只匹配正文。

服务仅对正文计算 SHA-256，保存为 `content_hash`。更新和回退时，MCP 将修改者记为 `agent`。

#### 返回参数

| 字段         | 类型    | 说明                           |
| ------------ | ------- | ------------------------------ |
| `id`         | string  | 知识 ID                        |
| `version`    | integer | 保存后的版本号，每次更新递增 1 |
| `updated_at` | string  | 本次保存时间                   |

#### 输入示例（新建知识）

```json
{
  "title": "数据交换格式",
  "content": "CSV 适合存储表格数据。",
  "content_format": "markdown",
  "category": "technology",
  "metadata": {"tags": ["CSV", "JSON"], "data": {"export_format": "CSV", "encoding": "UTF-8"}}
}
```

#### 返回示例（新建知识）

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "version": 1,
  "updated_at": "2026-12-26T09:00:00+08:00"
}
```

#### 输入示例（修改知识）

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "content": "CSV 适合存储表格数据，JSON 可以表达嵌套结构。",
  "change_description": "补充 JSON 的适用范围"
}
```

#### 返回示例（修改知识）

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "version": 2,
  "updated_at": "2026-12-26T10:00:00+08:00"
}
```

### 4.2 import_document

导入一份原始文件，可同时提交解析正文。服务将其保存为只读的归档文件。原始文件内容变更后，需重新导入。

#### 输入参数

| 参数             | 类型   | 必填 | 说明                                                                                                                               |
| ---------------- | ------ | ---- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `import_path`    | string | 是   | 原始文件路径，须指向服务进程可读取的普通文件，不支持 HTTP 下载。原始文件不存在返回 `not_found`，无权限或非普通文件返回 `forbidden` |
| `content`        | string | 否   | 完整解析正文，与 `content_path` 二选一                                                                                             |
| `content_path`   | string | 否   | 本地解析正文文件路径，与 `content` 二选一                                                                                          |
| `content_format` | string | 否   | 正文类型，提交正文时必填                                                                                                           |
| `metadata`       | object | 否   | 归档文件元数据，省略时默认 `{}`                                                                                                    |

内容相同的原始文件可以分别导入。归档文件名采用 `原始文件名主干_UUID前8位.扩展名`，冲突时每次多取 4 位。文件名或路径过长时，服务会返回 `invalid_argument`，提示改名后重试。

#### 返回参数

| 字段            | 类型   | 说明                                                      |
| --------------- | ------ | --------------------------------------------------------- |
| `id`            | string | 新分配的归档文件 ID，用于后续查询、更新解析结果或关联来源 |
| `filename`      | string | 原始文件名                                                |
| `storage_path`  | string | 归档文件相对归档根目录的路径                              |
| `absolute_path` | string | 归档文件在服务所在主机上的绝对路径                        |
| `file_hash`     | string | 归档文件的 SHA-256 哈希值                                 |

#### 输入示例

```json
{
  "import_path": "D:/Imports/数据交换格式.pdf",
  "content_path": "D:/Imports/数据交换格式.md",
  "content_format": "markdown"
}
```

#### 返回示例

```json
{
  "id": "22222222-2222-4222-8222-222222222222",
  "filename": "数据交换格式.pdf",
  "storage_path": "数据交换格式_22222222.pdf",
  "absolute_path": "D:\\Archivum\\storage\\数据交换格式_22222222.pdf",
  "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91"
}
```

### 4.3 index_document

登记或刷新外部文件的索引，可同时提交解析正文。服务读取外部文件并记录绝对路径、大小和哈希值，不复制或修改文件。至少提供 `id` 和 `path` 中的一项。

#### 输入参数

| 参数             | 类型   | 必填     | 说明                                                                                                                    |
| ---------------- | ------ | -------- | ----------------------------------------------------------------------------------------------------------------------- |
| `id`             | string | 至少一项 | 外部文件 ID。仅传 `id` 时读取已登记的路径，同时传 `path` 时更新路径。记录不存在、已删除或属于归档文件时返回 `not_found` |
| `path`           | string | 至少一项 | 服务进程可读取的普通文件路径。省略 `id` 时，按绝对路径登记或刷新外部文件                                                |
| `content`        | string | 否       | 完整解析正文，与 `content_path` 二选一                                                                                  |
| `content_path`   | string | 否       | 本地解析正文文件路径，与 `content` 二选一                                                                               |
| `content_format` | string | 否       | 文件类型，提交正文时必填                                                                                                |
| `metadata`       | object | 否       | 外部文件元数据，新建时默认 `{}`，刷新时传入则整体替换，省略则保留原值                                                   |

#### 返回参数

| 字段           | 类型    | 说明                                  |
| -------------- | ------- | ------------------------------------- |
| `id`           | string  | 外部文件 ID，刷新或更新路径时保持不变 |
| `filename`     | string  | 外部文件名                            |
| `storage_type` | string  | 存储类型，固定为 `external`           |
| `storage_path` | string  | 外部文件在服务所在主机上的绝对路径    |
| `file_size`    | integer | 外部文件大小，单位为字节              |
| `file_hash`    | string  | 外部文件的 SHA-256 哈希值             |

#### 输入示例（按路径登记）

```json
{
  "path": "D:/Research/数据交换格式.pdf",
  "content_path": "D:/Research/数据交换格式.md",
  "content_format": "markdown"
}
```

#### 返回示例

```json
{
  "id": "88888888-8888-4888-8888-888888888888",
  "filename": "数据交换格式.pdf",
  "storage_type": "external",
  "storage_path": "D:\\Research\\数据交换格式.pdf",
  "file_size": 48261,
  "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91"
}
```

#### 输入示例（刷新已登记的文件）

```json
{"id": "88888888-8888-4888-8888-888888888888"}
```

#### 输入示例（文件移动后更新路径）

```json
{
  "id": "88888888-8888-4888-8888-888888888888",
  "path": "D:/Papers/数据交换格式.pdf"
}
```

### 4.4 update_document

补交或更新归档文件和外部文件的解析正文及元数据。仅修改指定字段，未提供的字段保持原值。此操作不读取或修改文件本身。刷新外部文件的路径、大小或哈希值请使用 `index_document`。

#### 输入参数

| 参数             | 类型   | 必填 | 说明                                       |
| ---------------- | ------ | ---- | ------------------------------------------ |
| `id`             | string | 是   | 文件 ID，不存在或已删除时返回 `not_found`  |
| `content`        | string | 否   | 完整解析正文，与 `content_path` 二选一     |
| `content_path`   | string | 否   | 本地解析正文文件路径，与 `content` 二选一  |
| `content_format` | string | 否   | 文件类型，提交正文时必填                   |
| `metadata`       | object | 否   | 文件元数据，传入时整体替换，省略时保留原值 |

至少提供解析正文或 `metadata` 之一，否则返回 `invalid_argument`。

#### 返回参数

| 字段        | 类型   | 说明                           |
| ----------- | ------ | ------------------------------ |
| `id`        | string | 文件 ID                        |
| `filename`  | string | 文件名，归档文件保留原始文件名 |
| `file_hash` | string | 登记的文件 SHA-256 哈希值      |

#### 输入示例（直接提交正文）

```json
{
  "id": "22222222-2222-4222-8222-222222222222",
  "content": "JSON 支持嵌套结构，可以用数组组织多条记录。",
  "content_format": "txt"
}
```

#### 输入示例（从文件读取正文）

```json
{
  "id": "22222222-2222-4222-8222-222222222222",
  "content_path": "D:/Imports/数据交换格式.md",
  "content_format": "markdown"
}
```

#### 返回示例

```json
{
  "id": "22222222-2222-4222-8222-222222222222",
  "filename": "数据交换格式.pdf",
  "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91"
}
```

### 4.5 save_source

新建或修改来源信息。不提供来源 ID 时创建新来源，提供来源 ID 时仅更新指定字段。来源可独立保存，使用 `manage_knowledge_source` 管理知识引用，使用 `manage_source_document` 关联归档文件或外部文件。

#### 输入参数

| 参数           | 类型   | 必填       | 说明                                                                         |
| -------------- | ------ | ---------- | ---------------------------------------------------------------------------- |
| `id`           | string | 更新时必填 | 来源 ID，省略时新建来源，提供时更新指定来源，不存在或已删除返回 `not_found`  |
| `source_type`  | string | 新建时必填 | 来源类型，如 `paper`、`website`、`report`，更新时省略保留原值                |
| `title`        | string | 否         | 来源标题，新建默认 `null`，更新时省略保留原值                                |
| `url`          | string | 否         | 原始链接，新建默认 `null`，更新时省略保留原值                                |
| `published_at` | string | 否         | 来源发布时间，新建默认 `null`，更新时省略保留原值                            |
| `accessed_at`  | string | 否         | 来源获取时间，新建默认 `null`，更新时省略保留原值                            |
| `metadata`     | object | 否         | 来源元数据（如作者、DOI），新建默认 `{}`，更新时传入则整体替换、省略保留原值 |

更新时仅修改提供的字段，未提供的字段保持原值。至少需要提供一个待修改字段。

#### 返回参数

| 字段 | 类型   | 说明                              |
| ---- | ------ | --------------------------------- |
| `id` | string | 来源 ID，更新来源或建立关联时使用 |

#### 输入示例

```json
{
  "source_type": "report",
  "title": "数据交换格式"
}
```

#### 返回示例

```json
{
  "id": "33333333-3333-4333-8333-333333333333"
}
```

### 4.6 manage_knowledge_source

建立、更新或解除一篇知识对一个来源的引用，可记录原文位置和引用说明。修改引用不产生新的知识版本。

#### 输入参数

| 参数           | 类型   | 必填 | 说明                                                         |
| -------------- | ------ | ---- | ------------------------------------------------------------ |
| `action`       | string | 是   | `link` 建立或覆盖关联，`unlink` 解除关联                     |
| `source_id`    | string | 是   | 来源 ID，不存在或已删除返回 `not_found`                      |
| `knowledge_id` | string | 是   | 知识 ID，不存在或已删除返回 `not_found`                      |
| `locator`      | string | 否   | 仅 `link` 使用。记录页码、章节等原文位置，多处位置请合并填写 |
| `note`         | string | 否   | 仅 `link` 使用。填写引用说明                                 |

- 同一篇知识与同一来源之间最多有一条引用。重复 `link` 会整体替换 `locator` 和 `note`，省略的字段清空为 `null`。
- `unlink` 仅解除指定引用，保留知识和来源，引用不存在时返回 `not_found`。此时不能传 `locator` 或 `note`。

#### 返回参数

| 字段           | 类型   | 说明                                     |
| -------------- | ------ | ---------------------------------------- |
| `action`       | string | 本次执行的操作类型（`link` 或 `unlink`） |
| `source_id`    | string | 来源 ID                                  |
| `knowledge_id` | string | 知识 ID                                  |

#### 输入示例（建立引用）

```json
{
  "action": "link",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "knowledge_id": "11111111-1111-4111-8111-111111111111",
  "locator": "第 3 页"
}
```

#### 返回示例（建立引用）

```json
{
  "action": "link",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "knowledge_id": "11111111-1111-4111-8111-111111111111"
}
```

#### 输入示例（解除引用）

```json
{
  "action": "unlink",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "knowledge_id": "11111111-1111-4111-8111-111111111111"
}
```

#### 返回示例（解除引用）

```json
{
  "action": "unlink",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "knowledge_id": "11111111-1111-4111-8111-111111111111"
}
```

### 4.7 manage_source_document

建立、更新或解除一个来源与一份文件的关联，可记录关联说明。来源和文件可独立存在。归档文件和外部文件都支持与来源多对多关联。

#### 输入参数

| 参数          | 类型   | 必填 | 说明                                     |
| ------------- | ------ | ---- | ---------------------------------------- |
| `action`      | string | 是   | `link` 建立或覆盖关联，`unlink` 解除关联 |
| `source_id`   | string | 是   | 来源 ID，不存在或已删除返回 `not_found`  |
| `document_id` | string | 是   | 文件 ID，不存在或已删除返回 `not_found`  |
| `note`        | string | 否   | 仅 `link` 使用。填写文件关联说明         |

- 同一来源与同一份文件之间最多有一条关联。重复 `link` 会覆盖 `note`，省略时清空为 `null`。
- `unlink` 仅解除指定关联，保留来源和文件，关联不存在时返回 `not_found`。此时不能传 `note`。

#### 返回参数

| 字段          | 类型   | 说明                                     |
| ------------- | ------ | ---------------------------------------- |
| `action`      | string | 本次执行的操作类型（`link` 或 `unlink`） |
| `source_id`   | string | 来源 ID                                  |
| `document_id` | string | 文件 ID                                  |

#### 输入示例（关联归档文件）

```json
{
  "action": "link",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "document_id": "22222222-2222-4222-8222-222222222222",
  "note": "报告全文"
}
```

#### 返回示例（关联归档文件）

```json
{
  "action": "link",
  "source_id": "33333333-3333-4333-8333-333333333333",
  "document_id": "22222222-2222-4222-8222-222222222222"
}
```

### 4.8 delete

将指定的知识、文件记录或来源移入回收站（软删除）。归档文件和外部文件均保留在原处，历史版本、知识引用和来源与文件的关联均会保留，知识版本号不变。如需恢复，请调用 `restore`。

#### 输入参数

| 参数   | 类型   | 必填 | 说明                                              |
| ------ | ------ | ---- | ------------------------------------------------- |
| `type` | string | 是   | 数据类型：`knowledge`、`document` 或 `source`     |
| `id`   | string | 是   | 待删除的 ID，不存在或已在回收站时返回 `not_found` |

#### 返回参数

| 字段         | 类型   | 说明                   |
| ------------ | ------ | ---------------------- |
| `type`       | string | 已移入回收站的数据类型 |
| `id`         | string | 已移入回收站的 ID      |
| `deleted_at` | string | 软删除时间             |

#### 输入示例

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111"
}
```

#### 返回示例

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111",
  "deleted_at": "2026-12-26T10:05:00+08:00"
}
```

### 4.9 restore

将回收站中的指定数据恢复为有效状态，使其重新出现在常规查询、关键词检索和语义检索中。知识版本号保持不变，历史版本重新可见。知识引用和来源与文件的关联在两端均有效时重新可见。恢复外部文件记录不会重新读取文件。

#### 输入参数

| 参数   | 类型   | 必填 | 说明                                                |
| ------ | ------ | ---- | --------------------------------------------------- |
| `type` | string | 是   | 数据类型：`knowledge`、`document` 或 `source`       |
| `id`   | string | 是   | 回收站中对象的 ID，未删除或不存在时返回 `not_found` |

#### 返回参数

| 字段         | 类型   | 说明                          |
| ------------ | ------ | ----------------------------- |
| `type`       | string | 已恢复的数据类型              |
| `id`         | string | 已恢复的 ID                   |
| `deleted_at` | null   | 删除标记已清除，固定为 `null` |

#### 输入示例

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111"
}
```

#### 返回示例

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111",
  "deleted_at": null
}
```

### 4.10 rollback

将指定知识回退到某个历史版本。回退时自动保存当前版本的完整快照，恢复目标版本的标题、正文、正文格式、分类、元数据及引用关系，并生成新的最新版本，保留全部历史版本。

#### 输入参数

| 参数                 | 类型    | 必填 | 说明                                                           |
| -------------------- | ------- | ---- | -------------------------------------------------------------- |
| `id`                 | string  | 是   | 知识 ID，已删除的知识须先调用 `restore`                        |
| `version`            | integer | 是   | 目标历史版本号。快照不存在时返回 `not_found`，当前内容保持不变 |
| `change_description` | string  | 否   | 回退原因，省略时为 `null`                                      |

#### 返回参数

| 字段         | 类型    | 说明                 |
| ------------ | ------- | -------------------- |
| `id`         | string  | 知识 ID              |
| `version`    | integer | 回退后生成的新版本号 |
| `updated_at` | string  | 本次回退时间         |

#### 输入示例

将刚从回收站恢复的 v2 知识回退至初版。

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "version": 1,
  "change_description": "恢复初版"
}
```

#### 返回示例

```json
{
  "id": "11111111-1111-4111-8111-111111111111",
  "version": 3,
  "updated_at": "2026-12-26T10:07:00+08:00"
}
```

v3 的内容及知识引用与 v1 归档时一致，历史保留 v1 和 v2。来源信息、文件及二者之间的关联保持不变。回退保留最近一次审阅信息，即使 v1 曾经通过审阅，v3 也需要重新确认。

版本回退时同步恢复历史快照中的引用关系，不改变来源的删除状态。若来源已被永久删除，则将对应的引用信息保存在当前知识的 `metadata.missing_references` 中，不影响其余内容的恢复。

每条缺失引用包含 `source_id`、`locator` 和 `note`。系统将本次缺失的引用与目标版本已有的缺失引用合并，按 `source_id` 去重。信息冲突时以引用快照为准，已成功恢复的引用不计入缺失列表。

### 4.11 review

记录用户对知识当前版本或文件原件的审阅确认。仅在用户已阅读并明确确认后调用。知识传 `version`，归档文件和外部文件传 `file_hash`。确认文件时核对磁盘原件，审阅不更新正文或检索索引。

#### 输入参数

| 参数        | 类型    | 必填       | 说明                                                   |
| ----------- | ------- | ---------- | ------------------------------------------------------ |
| `type`      | string  | 是         | `knowledge` 表示知识，`document` 表示文件                |
| `id`        | string  | 是         | 知识或文件 ID，记录不存在或已删除时返回 `not_found`     |
| `version`   | integer | 仅知识必填 | 用户审阅的知识版本号，须为正整数                       |
| `file_hash` | string  | 仅文件必填 | 用户审阅的原件 SHA-256 哈希值，64 位小写十六进制字符串 |

知识版本已变化，或文件哈希与登记值或磁盘原件不符时，返回 `conflict`，原审阅记录保持不变。须重新读取并由用户确认，不能直接换用最新版本号或哈希值重试。

#### 返回参数

| 字段               | 类型    | 说明                                                 |
| ------------------ | ------- | ---------------------------------------------------- |
| `type`             | string  | 已审阅的数据类型                                     |
| `id`               | string  | 知识或文件 ID                                        |
| `reviewed_version` | integer | 仅审阅知识时返回，最近审阅通过的版本号               |
| `reviewed_hash`    | string  | 仅审阅文件时返回，最近审阅通过的原件哈希值           |
| `reviewed_at`      | string  | 审阅时间，重复确认同一版本或同一哈希时保留原确认时间 |

#### 输入示例（知识）

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111",
  "version": 3
}
```

#### 返回示例（知识）

```json
{
  "type": "knowledge",
  "id": "11111111-1111-4111-8111-111111111111",
  "reviewed_version": 3,
  "reviewed_at": "2026-12-26T10:10:00+08:00"
}
```

#### 输入示例（文件）

```json
{
  "type": "document",
  "id": "22222222-2222-4222-8222-222222222222",
  "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91"
}
```

#### 返回示例（文件）

```json
{
  "type": "document",
  "id": "22222222-2222-4222-8222-222222222222",
  "reviewed_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91",
  "reviewed_at": "2026-12-26T10:15:00+08:00"
}
```

## 5. 检索

### 5.1 search_semantic

按自然语言含义检索知识正文和文件解析正文中的相关片段，适合已知含义但难以确定原文措辞的场景。仅检索已完成向量索引的知识和文件。模型不可用，或检索范围内的知识和文件均未完成向量索引时，返回 `unavailable`。模型可用且检索范围内没有正文时，返回空列表 `hits: []`。

#### 输入参数

| 参数    | 类型    | 必填 | 说明                                                                                        |
| ------- | ------- | ---- | ------------------------------------------------------------------------------------------- |
| `query` | string  | 是   | 自然语言查询文本                                                                            |
| `scope` | string  | 否   | 检索范围：`knowledge` 仅查知识、`document` 仅查归档文件和外部文件、`all` 同时查两者（默认） |
| `limit` | integer | 否   | 返回的最大片段数，须为正整数，默认 `5`                                                      |

#### 返回参数

| 字段                   | 类型    | 说明                                                                              |
| ---------------------- | ------- | --------------------------------------------------------------------------------- |
| `model`                | string  | 本次检索使用的 Embedding 模型名称                                                 |
| `metric`               | string  | 相似度评分度量方式                                                                |
| `partial`              | boolean | 仅当检索范围内有知识或文件因索引未就绪而被跳过时返回 `true`，全部就绪时省略       |
| `hits`                 | array   | 按相关性从高到低排列的片段，无匹配时为 `[]`                                       |
| `hits[].chunk_id`      | string  | 分块 ID                                                                           |
| `hits[].knowledge_id`  | string  | 仅命中知识时返回，与 `document_id` 二选一                                         |
| `hits[].version`       | integer | 仅命中知识时返回当前版本号                                                        |
| `hits[].document_id`   | string  | 仅命中文件时返回，与 `knowledge_id` 二选一                                        |
| `hits[].file_hash`     | string  | 仅命中文件时返回，最近登记的原件 SHA-256 哈希值                                   |
| `hits[].review_status` | string  | `unreviewed` 未审阅、`reviewed` 已审阅、`modified` 修改后待复审                     |
| `hits[].content`       | string  | 命中分块的正文                                                                    |
| `hits[].location`      | object  | 分块在原文中的结构化位置（如页码、章节）                                          |
| `hits[].score`         | number  | 相关性分值，含义和数值方向由 `metric` 决定                                        |

#### 输入示例

```json
{
  "query": "哪种格式适合存储表格数据？",
  "scope": "all",
  "limit": 5
}
```

#### 返回示例

```json
{
  "model": "Qwen/Qwen3-VL-Embedding-8B",
  "metric": "cosine_similarity",
  "hits": [
    {
      "chunk_id": "66666666-6666-4666-8666-666666666666",
      "knowledge_id": "11111111-1111-4111-8111-111111111111",
      "version": 3,
      "review_status": "reviewed",
      "content": "CSV 适合存储表格数据。",
      "location": {},
      "score": 0.94
    },
    {
      "chunk_id": "55555555-5555-4555-8555-555555555555",
      "document_id": "22222222-2222-4222-8222-222222222222",
      "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91",
      "review_status": "reviewed",
      "content": "JSON 支持嵌套结构，可以用数组组织多条记录。",
      "location": {},
      "score": 0.89
    }
  ]
}
```

### 5.2 search_keyword

仅检索未删除的知识、归档文件和外部文件。PGroonga 对知识正文和文件解析正文的分块进行分词，匹配查询中的关键词并计算相关性得分。多个关键词以空白分隔，同一片段须匹配全部关键词（AND）。结果按得分从高到低排列，不依赖向量服务。

#### 输入参数

| 参数    | 类型    | 必填 | 说明                                                                             |
| ------- | ------- | ---- | -------------------------------------------------------------------------------- |
| `query` | string  | 是   | 查询文本，用空格、换行等空白分隔关键词                                           |
| `scope` | string  | 否   | `knowledge` 仅查知识，`document` 仅查归档文件和外部文件，默认 `all` 同时查询两者 |
| `limit` | integer | 否   | 返回的最大片段数，须为正整数，默认 `5`                                           |

服务按首次出现的顺序保留关键词，去掉重复项和不含字母、汉字或数字的项。每个关键词按普通文本处理，词内分词由 PGroonga 完成，`OR` 等输入不会改变组合方式。没有有效关键词时返回 `invalid_argument`。全文索引尚未就绪或检索范围内仍有正文未分块时返回 `unavailable`。

#### 返回参数

| 字段                   | 类型    | 说明                                                                              |
| ---------------------- | ------- | --------------------------------------------------------------------------------- |
| `terms`                | array   | 实际参与匹配的关键词列表，每项为字符串，保留原始写法                              |
| `hits`                 | array   | 按相关性从高到低排列的片段，无匹配时为 `[]`                                       |
| `hits[].chunk_id`      | string  | 分块 ID                                                                           |
| `hits[].knowledge_id`  | string  | 仅命中知识时返回，与 `document_id` 二选一                                         |
| `hits[].version`       | integer | 仅命中知识时返回当前版本号                                                        |
| `hits[].document_id`   | string  | 仅命中文件时返回，与 `knowledge_id` 二选一                                        |
| `hits[].file_hash`     | string  | 仅命中文件时返回，最近登记的原件 SHA-256 哈希值                                   |
| `hits[].review_status` | string  | `unreviewed` 未审阅、`reviewed` 已审阅、`modified` 修改后待复审                     |
| `hits[].content`       | string  | 命中分块的正文                                                                    |
| `hits[].location`      | object  | 分块在原文中的位置                                                                |
| `hits[].score`         | number  | 关键词匹配得分，数值越大表示匹配程度越高                                          |

#### 输入示例

```json
{
  "query": "嵌套 数组",
  "scope": "document",
  "limit": 5
}
```

#### 返回示例

```json
{
  "terms": ["嵌套", "数组"],
  "hits": [
    {
      "chunk_id": "55555555-5555-4555-8555-555555555555",
      "document_id": "22222222-2222-4222-8222-222222222222",
      "file_hash": "18e4a1772ad9c55e7d38ad4e351a8b274c24d5e623cb76b18fcd26f23ef0aa91",
      "review_status": "reviewed",
      "content": "JSON 支持嵌套结构，可以用数组组织多条记录。",
      "location": {},
      "score": 1.28
    }
  ]
}
```

## 6. 错误处理

工具调用出现错误时，返回结果中的 `isError` 为 `true`：`content` 提供可读的错误说明，`structuredContent.code` 标识错误类别供判断如何处理，`structuredContent.message` 描述具体原因。连接中断、请求格式非法或工具不存在等底层 MCP 协议错误，按工具规范另行处理。

| 错误码             | 含义                                                                                               | 建议处理                                                                              |
| ------------------ | -------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `invalid_argument` | 缺少必填字段、参数类型或取值不合法、参数组合冲突，或 SQL 语法有误                                  | 按参数说明和错误提示修正请求后重试                                                    |
| `not_found`        | 指定的表或视图、知识、文件、来源、关联或历史快照不存在，或当前状态不允许操作（如目标已在回收站中） | 核对名称、ID、版本号及回收站状态后再操作                                              |
| `conflict`         | 审阅时知识版本、文件哈希或登记路径发生变化                                                         | 核对当前内容，必要时刷新外部文件索引，待用户再次确认后提交                            |
| `forbidden`        | 访问未公开的数据、执行禁止的操作、权限不足或指定的路径不是普通文件                                 | 检查操作权限和 `get_schema` 公开的范围，导入或索引时使用服务进程可读取的普通文件      |
| `timeout`          | 执行超时                                                                                           | 缩小查询范围后重试，若为写入操作且结果不明，先通过 `query_sql` 确认状态再决定是否重试 |
| `unavailable`      | 外部依赖暂时不可用，或检索索引尚未就绪                                                             | 稍后重试，或先通过 `query_sql` 读取已保存的正文                                       |
| `internal_error`   | 服务内部处理失败                                                                                   | 稍后重试，若持续失败则检查服务运行状态                                                |

以下为 `query_sql` 查询执行超时的返回示例。

```json
{
  "isError": true,
  "content": [
    {"type": "text", "text": "查询执行超时"}
  ],
  "structuredContent": {
    "code": "timeout",
    "message": "查询执行超时"
  }
}
```
