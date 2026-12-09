# 4zassets

4zrcin 的资产库：一个 Go module，实例级的实体索引。账本回答「我们声称什么」，资产库回答「这是不是同一个东西、它在层级里的位置、谁见过它、测过没有」。事实与证据仍只在外壳的项目账本里，界面在外壳仓。

三个包：

- `model`：实体类型（根域名、子域名、IP、服务、应用、端点）、归一化、去重键与父子关系
- `query`：资产查询语言
- `store`：带版本的 SQLite 存储——事实镜像、覆盖度、候选、查询执行

## 在 4zrcin 里的位置

- 外壳 [4zrcin](https://github.com/c1ayooo/4zrcin) 经 `go.mod` 的 `replace => ../4zassets` 引入：host 与 service 事实写入时镜像进资产库，资产页与候选工具读它。
- 本仓不依赖 harness，也不依赖外壳。

## 构建与测试

```sh
go build ./...
go vet ./...
go test ./...
```

存储测试用临时目录里的文件库，不连外部服务。

## 文档

- [docs/4zassets.md](docs/4zassets.md)：实体模型、去重键、存储版本、覆盖度口径与已知限制
- [AGENTS.md](AGENTS.md)：给编码 agent 的硬规则

## 许可

本仓以 AGPL-3.0 发布，见 [LICENSE](LICENSE)；移植来源见 [NOTICE](NOTICE)。
