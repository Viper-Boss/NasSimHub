# 正式签名发布与离线验证说明（NasSimHub + RustSimHub）

## 1. 跨仓库兼容与升级顺序

1. **先升级 NasSimHub**（`amd64` 或 `arm64`，按目标主机架构校验 `target_arch` 与 `min_compatible_version`）。
2. **再逐台升级 RustSimHub 棒子**（按 `ufi003-v02` 或 `ufi001c` 板型校验 `board`、`arch: aarch64`、`schema_min`/`schema_max` 与 `epoch`）。
   - 分批升级队列（`internal/rustsimbt/batch_upgrade.go`）先选一台**空闲设备**（在线、无通话、无租约、非升级中）。
   - 新版本启动并通过健康检查（在线 + 目标版本 + 健康态 + 未回退）后才进入下一台。
   - 发生 `upgrade_failed`、`upgrade_interrupted`、`device_rolled_back`、`target_changed` 或 `health_check_failed` 时**立即暂停队列并记录明确原因**。

## 2. NasSimHub 构建与离线签名验证

- 清单与验签：`internal/release/package_manifest.go`（域 `NasSimHub.PackageManifest.v1\0`，Ed25519 签名）。
- 构建脚本：`scripts/build-signed-release.sh`（支持 `linux/amd64` 与 `linux/arm64`，产出 `nassimhub-linux-{amd64,arm64}.tgz`、`SHA256SUMS`、`release-manifest-{amd64,arm64}.signed.json`）。
- 离线测试密钥演练（**仅测试密钥，不含生产密钥**）：
  ```bash
  bash scripts/build-signed-release.sh --version v1.5.0 --min-compatible v1.4.0 --test-key --out /tmp/nsh-rel
  ```

## 3. RustSimHub 签名包离线验证

- 使用 `tools/product-release/signed_release.py` 与 `test_signed_release.py`，复用既有 `RSHAPP01` 包格式与 `RustSimHub.AppManifest.v1\0` 签名域。
- 支持板型：`ufi003-v02` 与 `ufi001c`（均 `aarch64`），离线验证涵盖签名校验、篡改拒绝、错板型拒绝及低版本/低 epoch 回退拒绝。

## 4. 当前发布就绪状态（重要）

| 项目 | 状态 | 阻塞 / 说明 |
| :--- | :--- | :--- |
| 构建与清单格式 | **就绪（离线已验证）** | NasSimHub `amd64`/`arm64` 打包、签名、验签与错误架构拒绝均已通过测试密钥验证。 |
| 分批升级队列控制 | **就绪（离线单测通过）** | 空闲优先、健康门禁与 5 类自动暂停原因均已通过 `TestBatchUpgrader*`。 |
| **正式包是否可公开发布** | **否（BLOCKED）** | 需维护方使用**生产离线签名私钥**签发，不得使用测试密钥发布。 |
| **实机是否可回退** | **待实机验证（BLOCKED）** | 本机无物理 `ufi003-v02` / `ufi001c` 与 `cargo/rustc` 工具链；需在 WSL 构建并由维护者在双板型上完成实机升级与回退验收。 |
