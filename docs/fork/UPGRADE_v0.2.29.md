# 0.2.29-clawai.1

在定制版 `f7cd1bc` 上合入 [v0.2.26 到 v0.2.29 的上游变更](https://github.com/Wei-Shaw/sub2api/compare/v0.2.26...v0.2.29)，对应上游提交 `b0d97176144fddc6e860a011bb43e10397650165`。构建使用 Go 1.27.5 和 pnpm 11.20.0。请使用本仓库的构建产物，不要直接切换到官方镜像。

- 新增 GPT-6.3 Astra 定价与推理策略、Ollama Cloud、跨平台账号池和可选请求压缩。模型能否使用还取决于账户能力、分组配置和渠道定价。
- 保留多分组密钥的组间消歧、订阅和费用预留。组内账号池优先采用明确声明的模型；Kiro 仍不加入组合池。多分组 Codex 客户端请使用 HTTP/SSE；`format=codex` 和 `client_version` 均按首选组返回目录。
- 保留按请求字节数及最大输出上限预留的规则，以及 OAuth 在上游明确降档时按较低档位结算的行为。OpenAI API Key 自定义中转可显式开启忽略 `default` 回显，默认关闭。升级不自动修改已有账户或鹈鹕测智配置。
- 新增 `243_ollama_cloud_channel_monitor_provider.sql`，将两张监控表的 provider 约束扩展为同时包含 `ollama_cloud` 与 `kiro`。迁移按文件名和摘要执行，不要编辑已执行的 `246`、`247`、`253`、`254` 迁移。升级前备份 PostgreSQL，保留原后端镜像和独立前端指针。回退前检查是否已写入仅新版本支持的平台配置，不要用旧备份直接覆盖新账单。
