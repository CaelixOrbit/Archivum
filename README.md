# Archivum

Archivum 是一个基于 Go、PostgreSQL 和 pgvector 构建的个人知识库服务，通过 MCP 为外部 AI Agent 提供知识存储、版本管理、来源追溯及检索能力。

资料收集、文件解析、内容整理和知识分析由外部 Agent 完成，Archivum 负责数据的持久化管理与检索。

项目支持本地部署，并可扩展至 NAS 等服务器环境。

> 项目正在开发中，部分功能尚未实现。

## 主要功能

- **文件归档**：保存各类原始文件及其解析正文，支持文件元数据管理与内容检索。
- **知识管理**：支持 Markdown、TXT、HTML 等文本格式，提供知识的增删查改与分类管理。
- **结构化数据管理**：支持多种类型的结构化数据存储，提供灵活的数据查询、筛选与统计分析能力。
- **版本管理**：自动保存知识的完整历史版本，支持历史查询与版本回退。
- **来源追溯**：建立知识、结构化数据与原始资料之间的引用关系，支持追溯至具体文件、网页及原文位置。
- **数据存储**：采用 PostgreSQL 与文件系统相结合的存储方案，原始文件保存在文件系统中，文本知识、解析正文、结构化数据、元数据及语义向量等统一保存在数据库中。
- **多方式检索**：支持全文检索、元数据检索、结构化查询及语义检索，允许外部 Agent 自由组合不同检索方式。

## 系统架构

Archivum 采用模块化单体架构，通过 MCP 为外部 AI Agent 提供数据写入、数据查询和语义检索三类接口。

```mermaid
flowchart TD
    A[外部 AI Agent] --> B[MCP Server]

    subgraph Archivum
        B --> C[数据写入]
        B --> D[数据查询]
        B --> E[语义检索]
    end

    C --> F[(PostgreSQL + pgvector)]
    C --> G[文件系统]
    C --> H[Embedding Model]

    D --> F

    E --> F
    E --> H
```

- **数据查询**：通过只读 SQL 执行数据查询，支持筛选、排序、聚合、关联查询及统计分析。
- **数据写入**：由 Go 服务统一执行，负责数据的新增、修改、删除、恢复、版本管理及索引维护。
- **语义检索**：通过 Embedding 模型生成查询向量，使用 pgvector 进行相似度检索。

## 快速开始

### 环境要求

- Go 1.27.4
- PostgreSQL 19
- pgvector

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

**选择远程服务会向该服务发送查询文本以及未删除知识和文件解析正文的分块，包括启用前已入库的当前正文。** 请先确认服务地址和数据范围。

启用后，服务启动时自动补齐索引，写入后在后台更新。每个分块最多 800 个 Unicode 码点，相邻分块的目标重叠长度为 80 个码点。服务地址、模型名、请求维度或实际维度不同的向量分表保存，自动建表需要数据库账户对 `chunks` 所在模式拥有 `CREATE` 权限。

调用 [`search_semantic`](docs/MCP接口设计.md#51-search_semantic) 时传入 `query`，默认同时检索知识与文件，最多返回 5 个片段。模型不可用或索引未就绪时返回 `unavailable`。如需重建当前模型的全部有效向量，执行 `go run . --reindex`，完成后程序退出。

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
