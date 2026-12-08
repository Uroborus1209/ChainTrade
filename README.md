# 单证上链系统

基于长安链（ChainMaker）的跨境贸易电子单证上链系统。项目围绕贸易单证的链上存证、查询、生命周期管理及相关业务协同流程构建，当前公开版本为基础功能源码整理版。

[![License: Apache-2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

本项目采用 **Apache License 2.0**，详见仓库根目录的 `LICENSE` 文件。第三方依赖及其各自许可仍以对应上游项目声明为准。

本包是冻结版本的源码整理件，不是可直接启动的完整部署包。

- contract/：智能合约 R1 v1.1.1，原Go模块目录结构。
- backend/：Go后端 v1.0.0，包括HTTP接口、SDK、身份认证、文件管理、交易恢复及SQLite迁移。
- frontend/：Vue前端 7K Final，包括页面、组件、路由、状态管理、API和构建配置。
- gateway/：最终HTTPS静态网关及证书生成代码。
- runtime/：实际运行管理代码，保留必要入口appctl.sh（非测试/验收脚本）。

本整理版基于中文注释源码，进一步清理了开发环境专属目录引用，并将快照、SDK、CMC、备份及运行发行目录改为通用默认路径或环境变量配置。此次调整不改变合约业务逻辑、权限规则、HTTP接口、数据结构或依赖版本。前端提交副本同时保留此前对package.json和tsconfig.json中测试命令及引用的清理；package-lock.json与依赖版本保持不变。

工具链：合约 Go 1.18.10（以go.mod为准）；后端 Go 1.27.4；前端 Node.js 24.23.0 / npm 11.21.3。前端可在依赖可用时执行 npm ci、npm run build；后端及合约按各自go.mod和原工程配置构建。未附第三方依赖缓存。

运行仍需ChainMaker 2.3.4四节点、原CMC/SDK配置、独立数据及证书，并按原部署流程提供运行管理器所需的冻结二进制、静态产物和数据/构建校验配置。源码包不含这些私有材料或实际部署产物。后端的本地演示密码策略属于原运行代码的独立build tag分支，并非测试文件；正式构建不应启用该演示策略。

## 本地配置与运行边界

源码中不再绑定开发者个人工作目录。需要本地运行时，可通过环境变量或命令行参数提供部署路径：

- `CHAINTRADE_SNAPSHOT`：身份与业务基线快照的绝对路径，默认 `~/.config/chaintrade/final_snapshot.json`。快照必须与源码中的固定 SHA256 基线一致。
- `CHAINMAKER_SDK_DIR`：包含七个角色 SDK 配置文件的目录，默认 `~/chainmaker-go/tools/cmc/testdata`。该目录及配置文件应由部署者在本地准备，不应提交真实证书或私钥。
- `CHAINMAKER_CMC_DIR`：CMC 工具目录，默认 `~/chainmaker-go/tools/cmc`。
- `CHAINTRADE_BACKUP_DIR`：初始化恢复时使用的私有备份目录，默认 `~/.local/share/chaintrade/backup`。
- `CHAINTRADE_BACKEND_DIR`：本地运行管理器所需冻结后端发行目录，默认项目根目录。
- `CHAINTRADE_NODE_BIN`：前端开发运行所用 Node.js 可执行文件，默认从 `PATH` 查找 `node`。

`runtime/manager.py` 依赖发行包中的 `config/`、`bin/` 和 `frontend/dist/` 完整性清单及冻结后端文件；这些部署产物不包含在本源码仓库中。`runtime/serve.py` 是独立的本地前台运行入口，也需要事先准备对应后端二进制、前端依赖和 ChainMaker 环境。仅克隆本仓库不能直接启动完整系统。

公开仓库仅保留源码与通用说明。真实节点证书、私钥、SDK 配置、身份快照、业务数据库、备份目录和运行日志必须在本地单独保存。`.gitignore` 是辅助措施，提交前仍需检查暂存区和完整 Git 历史。

已排除测试、Mock、测试样本、历史补丁、验收工具、开发辅助脚本、二进制、dist、node_modules、日志、数据库、PDF原件、证书及私钥。模拟结算（SIMULATED），production_ready=false。提交前仍应人工检查源码中的本机配置及可能的敏感常量。

本包未重新编译或执行真实业务测试；SHA256SUMS仅用于本包文件完整性检查。
