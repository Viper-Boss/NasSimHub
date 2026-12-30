# 离线核对 NAS 发布证据

在已审阅的本地仓库中运行。工具只读本地 `origin/main`、标签指向的提交和提交内的 `VERSION`，不会获取最新引用。缺少标签时以本地主线作初查，主线与标签仍记为未验证。

```sh
python3 -I scripts/release_evidence.py --tag v1.55.0 --stage stable \
  --records /review/records.json --rehearsal /review/rehearsal.log \
  --install /review/install.md --changelog /review/changelog.md
```

版本号为示例。`--stage` 与[签名包演练](signed-release-verification.md)一致，支持 test、pilot、preview 和 stable。test 始终保留未验证状态。preview 要求 beta 或 rc 标签。演练日志取 `rehearse_native.py` 输出的最后一行 JSON，核对渠道、版本、两架构、升级源和模拟切换结果。脚本不会再次验签或执行演练。

未指定文档时读取相应提交的 README.md 与 CHANGELOG.md。安装说明需要明确标出三段版本号并包含 install.sh 或 nsh-native.py 命令。变更日志需要带版本号的 Markdown 标题及正文。工具仅检查这些标记，命令是否可用及内容准确性仍需人工核对。

管理员提供的记录示例如下。省略的项目会显示未验证。将 SHA 替换为完整提交哈希。

```json
{
  "tag": "v1.55.0", "stage": "stable", "sha": "SHA",
  "ci": {
    "swift": [
      {"sha": "SHA", "url": "https://github.com/example/project/actions/runs/12", "result": "cancelled", "reason": "runner_shortage"},
      {"sha": "SHA", "url": "https://github.com/example/project/actions/runs/12/attempts/2", "result": "success"}
    ]
  },
  "hardware": {
    "amd64": {
      "kind": "physical", "sha": "SHA", "tag": "v1.55.0",
      "install": {"result": "success", "ref": "lab-01-install"},
      "rollback": {"result": "success", "ref": "lab-01-rollback", "restored_tag": "v1.54.0"}
    }
  }
}
```

- 分别填入 go、web、deploy、android、swift。按时间从早到晚列出每次 GitHub Actions 运行和独立链接，保留 Swift 的原始取消原因。最新一次结果计入汇总。failure 和 timed_out 算失败，cancelled、skipped、pending 和缺项算未验证。不同提交或重复的尝试链接会标出不一致。
- amd64、arm64 各需实机安装与回退记录。ref 是管理员保存的脱敏验收单编号。回退还需较旧的恢复版本。模拟演练无法代替实机验收。原始记录的真实性、硬件身份及网络端状态由管理员核实，避免在文件中放入密钥、个人资料或带令牌的 URL。
- 退出码 0 表示记录匹配，1 表示未验证、失败或不一致，2 表示输入或工具错误。报告不会标记发布就绪或已发布，也不会签名、上传、安装或操作设备。

运行临时仓库测试可使用 `python3 -I scripts/tests/test_release_evidence.py -v`。
