# 本机真实显卡测试记录（RTX 5060 Ti）

时间：2026-12-24 18:02–18:04（Asia/Shanghai）
显卡：NVIDIA GeForce RTX 5060 Ti，16GB 显存，计算能力 12.0（sm_120），驱动 620.70.06

## 做了什么
用本轮改造后的 `aisuan gpu stress gpuburn 60 --detach --json` 启动真实压测任务：
- 任务 ID：`task-486afa62-0d02-4a99-ab61-8e3cefdca547`
- 工具：`/opt/aisuan/tools/gpu-burn/gpu_burn 60`（真实 GPU 压力测试，持续 60 秒）
- 结果：任务 `completed`，退出码 0，`ok_gpus=1`、`faulty_gpus=0`，日志结尾 `GPU 0: OK`，全程计算错误 `errors: 0`。

## 运行中的真实观测（每 5 秒一次，见 gpuburn-monitor-5060.log）
| 时间 | 温度 | 功耗 | 利用率 | 显存占用 |
|---|---|---|---|---|
| 18:02:39 | 57.9°C | 180.0 W | 100% | 14302 MiB |
| 18:02:59 | 61.2°C | 180.0 W | 100% | 14302 MiB |
| 18:03:19 | 62.9°C | 180.0 W | 100% | 14302 MiB |
| 18:03:39 | 63.0°C | 180.0 W | 100% | 14302 MiB |
| 跑完后 | 35.6°C | 13.5 W | 0% | 20 MiB |

- 压测前温度 30.5°C；60 秒内最高观测 63.2°C，未触及 85°C 温度保护线。
- 计算吞吐约 17436–17552 Gflop/s，全程 0 错误。
- 任务结束后自动恢复空闲状态（温度回落、显存释放）。

## 文件
- `task-5060.json`：任务最终状态（`task show --json` 原始输出）
- `run.log`：压测工具完整日志，含进度 5/25/50/75/100% 和 `Tested 1 GPUs: GPU 0: OK`
- `gpuburn-monitor-5060.log`：压测期间 `nvidia-smi` 采样记录
