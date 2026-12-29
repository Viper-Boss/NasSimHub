# NasSimHub 本机中文转写

适用于原生 systemd 部署、同一网络命名空间的 ARM64 飞牛。需要 Python 3.11、glibc、libopus.so.0、libatomic.so.1、libstdc++.so.6 和 libgcc_s.so.1。API 须启用加密存储。账号在 AI 助理授权所需线路，确认有权处理录音后在录音详情手动触发。

## 构建和部署

1. 在可信的联网构建机运行 `python3 build.py --out /tmp/asr-build`。脚本仅下载固定版本的公开模型、ARM64 wheel 和许可证，按固定 SHA-256 校验。打印产物校验值。缓存齐全时加 `--offline` 可完全离线构建。构建目录请放在源码仓库之外。
2. 把 `nassimhub-asr-arm64.tar.gz` 复制到 NAS，独立比对 SHA-256，在空目录解压。以 root 运行 `sh install.sh`。脚本只支持首次安装，遇到同名目录、服务或配置就停止。它校验内容，在 /vol2/nassimhub-asr 安装并启动 nassimhub-asr.service，等待模型初始化检查成功，再给 nassimhub-api.service 安装独立的 90-local-asr.conf。脚本不会重启 API。
3. 随升级执行 `systemctl restart nassimhub-api.service`。检查 `curl --noproxy '*' -fsS http://127.0.0.1:18089/healthz` 和 API 进程实际环境中的 NASSIMHUB_LOCAL_ASR_URL=http://127.0.0.1:18089/v1。已有 EnvironmentFile 如果定义同名变量，将覆盖 drop-in。无需改动接听助手的 AI 参数。健康检查代表服务启动时已创建 Opus 解码器和 Vosk 识别器，实际语音识别质量和耗时需另行验收。
4. 回退时在解压目录或安装目录运行 `sh rollback.sh`，随后重启 nassimhub-api.service。脚本会比较配置，停用独立服务并撤下匹配的配置文件，保留模型和安装目录，不操作业务数据。若原有 AI 基地址也在回环地址，API 仍按原规则回退到该地址。

## 限制与隐私

只在 127.0.0.1:18089 提供 GET /healthz 和 POST /v1/audio/transcriptions。兼容 NasSimHub Go 客户端的 multipart model 与 file，model 仅作为兼容字段，所有请求都使用同一个本地中文模型。忽略文件名，拒绝浏览器 Origin、代理头和非预期 Host。本机其他进程仍可直接提交音频，勿公开或反向代理该端口。应用没有对外请求、文件读取接口、录音缓存、请求日志或云端回退。systemd 限制连接、文件系统写入、核心转储与内存。录音转写由 NasSimHub 按账号加密保存。此服务仅接收 model 和 file，使用时请将 NASSIMHUB_AI_ASR_FORMAT 保持为默认 json。Vosk 词级结果齐全时自动返回分句起止时间。

上限为 24 MiB、单段 1 小时、12,000 字。支持单流 Ogg Opus（声道映射 0）及 8 或 16 kHz、16 位单声道 PCM WAV。识别输入为 16 kHz 单声道。一次只处理一个请求，忙时返回 429。子进程按需加载模型，52 秒后终止并返回 504，空结果或无效音频返回 422。长录音在低功耗设备上可能提前超时，不保存半段结果。系统服务内存限额 640 MiB。源码目录下可运行 `python3 -B -m unittest -v` 检查协议和错误处理，测试使用替身，不读取通话。

## 来源与授权

- [Alpha Cephei 中文小模型 vosk-model-small-cn-0.22](https://alphacephei.com/vosk/models) 采用 Apache-2.0，官方 [模型清单](https://alphacephei.com/vosk/models/model-list.json) 中 MD5 为 d1a8e82933dcc7632667c036b0bb3dbb。构建使用已核对发布文件的固定 SHA-256。
- [Vosk API](https://github.com/alphacep/vosk-api) 采用 Apache-2.0，libvosk.so 取自 [PyPI 0.3.45](https://pypi.org/project/vosk/0.3.45/#files) manylinux2014_aarch64 原始 wheel。归档附带 [Apache-2.0 许可](https://www.apache.org/licenses/LICENSE-2.0.txt)，模型与库未修改。libopus 使用 NAS 已安装的系统库。
