# 0.2.26-clawai.1

基于定制版 `343197b` 合入[上游 v0.2.24 至 v0.2.26 的差异](https://github.com/Wei-Shaw/sub2api/compare/v0.2.24...v0.2.26)。上游目标标签对应 `9494105c7e350937a61bd78b3f913a5a10867f58`。本说明适用于源码升级，不代表生产站点已经切换版本。

- 流式协议：Chat → Responses 遇到长度截断时现在以 `response.incomplete` 收尾，而不再表示成功完成。依赖结束事件的客户端应同时处理 `response.completed` 和 `response.incomplete`。
- 用量与计费：原生 Anthropic 流中断时保留 `message_start` 已上报的输出 token；Kimi 的 `k3.1-pro` 裸模型 ID 有内置参考价。升级时核对已有自定义定价。定制版的并发费用预留和结算策略继续保留。
- 调度：Antigravity 全池配额耗尽时返回 503/502，不再套用原 429 响应体透传规则。实际响应模型显示仍由渠道开关控制，默认关闭。
- 鹈鹕测智保留可编辑提示词、单组 15 分钟等待上限及失败用量提示；Kiro、登录表单和界面定制继续使用本分支实现。

本次没有新增 SQL 迁移；不要用官方镜像覆盖定制版。完整改动见 [v0.2.25](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.25) 和 [v0.2.26](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.26) 发布说明。
