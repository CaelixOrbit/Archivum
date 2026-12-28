# Archivum

Archivum 是一个基于 Go、PostgreSQL 和 pgvector 构建的个人知识库服务，通过 MCP 为外部 AI Agent 提供知识存储、版本管理、来源追溯及检索能力。

资料收集、文件解析、内容整理和知识分析由外部 Agent 完成，Archivum 负责数据的持久化管理与检索。

项目支持本地部署，并可扩展至 NAS 等服务器环境。

> 项目正在开发中，部分功能尚未实现。

## 主要功能

- **文件管理**：支持归档原始文件或索引外部文件，两类文件均可关联来源、管理元数据和检索解析正文。
- **知识管理**：支持 Markdown、TXT、HTML 等文本格式，提供知识的增删查改与分类管理。需要筛选或统计的属性可保存在 JSONB 元数据中。
- **版本管理**：自动保存知识的完整历史版本，支持历史查询与版本回退。
- **内容审阅**：按知识版本号或文件原件的哈希值记录审阅结果。关键词和语义检索均标明未审阅、已审阅或修改后待复审。
- **来源追溯**：建立知识与原始资料之间的引用关系，支持追溯至具体文件、网页及原文位置。
- **数据存储**：采用 PostgreSQL 与文件系统相结合的存储方案，原始文件保存在文件系统中，文本知识、解析正文、元数据及语义向量等统一保存在数据库中。
- **多方式检索**：支持结构化与元数据查询、关键词检索及语义检索，允许外部 Agent 自由组合不同检索方式。

## 系统架构

Archivum 采用模块化单体架构，通过 MCP 为外部 AI Agent 提供数据写入、数据查询、关键词检索和语义检索四类接口。

```mermaid
flowchart TD
    A[外部 AI Agent] --> B[MCP Server]

    subgraph Archivum
        B --> C[数据写入]
        B --> D[数据查询]
        B --> I[关键词检索]
        B --> E[语义检索]
    end

    C --> F[(PostgreSQL + pgvector + PGroonga)]
    C --> G[文件系统]
    C --> H[Embedding Model]

    D --> F
    I --> F

    E --> F
    E --> H
```

- **数据查询**：通过只读 SQL 执行数据查询，支持筛选、排序、聚合、关联查询及统计分析。
- **数据写入**：由 Go 服务统一执行，负责数据的新增、修改、删除、恢复、版本管理及索引维护。
- **关键词检索**：通过 PGroonga 对知识正文和文件解析正文进行全文检索，按相关性返回匹配的文本片段。
- **语义检索**：通过 Embedding 模型生成查询向量，使用 pgvector 进行相似度检索。

## 快速开始

### 环境要求

- Go 1.27.4
- PostgreSQL 19
- pgvector
- PGroonga

### 初始化数据库

创建 PostgreSQL 数据库。

```sql
CREATE DATABASE knowledge_db;
```

连接到 `knowledge_db`，执行[数据库初始化 SQL](docs/数据库表定义.md#创建命令)。

### 配置环境变量

将项目根目录下的 `.env.example` 复制为 `.env`，填写数据库连接信息。

```dotenv
DATABASE_URL=postgres://postgres:YOUR_PASSWORD@localhost:5432/knowledge_db
```

### 语义检索（可选）

未设置 `EMBEDDING_MODEL` 时不调用模型，`search_semantic` 返回 `unavailable`，其他工具仍可使用。要启用检索，请先准备支持 OpenAI 兼容 `/embeddings` 接口的服务，在环境变量或 `.env` 中填写以下配置并重启。非空环境变量优先。

| 配置 | 说明 |
| --- | --- |
| `EMBEDDING_MODEL` | 服务提供的模型名称，例如 `bge-m3` |
| `EMBEDDING_BASE_URL` | 默认使用本机 `http://localhost:11434/v1`，不自动切换到云端 |
| `EMBEDDING_API_KEY` | 仅服务要求认证时填写 |
| `EMBEDDING_DIMENSIONS` | 仅模型支持指定维度时填写正整数，省略或设为 `0` 时使用模型默认维度 |
| `EMBEDDING_BATCH_SIZE` | 每次向量请求最多提交的文本条数，须为正整数，默认 `8`。修改后重启 Archivum 生效，无需重建已有向量 |

**选择远程服务会向该服务发送查询文本以及未删除知识和文件解析正文的分块，包括启用前已入库的当前正文。** 请先确认服务地址和数据范围。

启用后，服务在后台按批次生成并保存向量。中断后重试或重启时，只补齐缺失的向量。该过程和手动重建向量均不会读取外部文件。服务地址、模型名、请求维度或实际维度不同的向量分表保存，自动建表需要数据库账户具有相应的建表权限。

如需手动重建当前模型的全部向量，执行以下命令，每篇知识或文件的向量全部生成成功后才覆盖该篇的旧向量

```bash
go run . --reindex
```

### 运行

```bash
go run .
```

### 构建

```bash
go build -o archivum .
```

Windows 环境下执行：

```powershell
go build -o archivum.exe .
```
