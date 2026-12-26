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
