# CX 网卡端口速率与通道宽度设计

已确认：CX 网卡需要显示 `mlxlink` Operational Info 中的 `Speed` 与 `Width`，并拆成两列，不合并显示。

- 采集命令：对每个 CX 关联的 RDMA 端口的每个端口执行 `mlxlink -d <RDMA 设备> -p <端口>`，例如 `mlxlink -d mlx5_0 -p 1`。
- JSON：在 `rdma_ports[]` 中新增 `speed`、`width`，保存原始值；查询失败或字段缺失为 `unknown`，不中断其余采集。
- 文本：CX 网卡表新增 `网络速率`、`通道宽度` 两列。单端口直接显示值；同一卡多个端口时分别显示为 `端口1: 400G；端口2: 200G` 和 `端口1: 4x；端口2: 2x`。
- 不恢复已删除的光模块/线缆字段。
