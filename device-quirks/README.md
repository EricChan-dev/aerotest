# AeroTest Device Quirks 开源机型与 ROM 兼容规则库

`device-quirks` 是 AeroTest 的开源声明式机型与 ROM 兼容规则库，用于沉淀不同手机厂商、定制 ROM（MIUI / HyperOS、EMUI / MagicOS、ColorOS / OriginOS、HarmonyOS NEXT、iOS 17–26 等）在真机调试、自动化测试与低延迟投屏过程中遇到的系统弹窗、权限策略与推荐投屏参数。

AeroTest Server 内置了基础规则快照，同时支持通过本地热覆盖目录或手动同步规则包 URL 实现**零重启、零重新编译**的规则更新。

---

## 目录结构

```text
device-quirks/
├── README.md                     # 本说明文档
├── schema.json                   # 规则包 JSON Schema（Draft 2020-12）
├── index.json                    # 规则库索引清单
├── android-xiaomi-hyperos.json   # 小米 / Redmi / POCO（MIUI & HyperOS）
├── android-huawei-honor.json     # 华为（EMUI）& 荣耀（MagicOS）
├── android-oppo-vivo.json        # OPPO / OnePlus / realme（ColorOS）& vivo / iQOO（OriginOS）
├── harmonyos-next.json           # HarmonyOS NEXT（hdc & 权限/信任弹窗）
└── ios-17-26.json                # iOS 17–26（信任此电脑、系统权限与 WDA 建议）
```

---

## 本地热覆盖与热重载

### 1. 本地热覆盖路径

将自定义或最新下载的 `*.json` 规则包放入本地目录：

- 默认路径：`~/.aerotest/quirks/`（服务端配置了自定义 `dataDir` 时为 `<dataDir>/quirks/`）

加载优先级与合并规则：
1. AeroTest Server 启动时先加载内置默认规则集（`source: "builtin"`）；
2. 随后扫描本地 `quirks/*.json`（自动跳过 `index.json` 与 `schema.json`），标记为 `source: "local"`；
3. 若本地规则包的 `id` 与内置规则包相同，**本地规则包优先并完整覆盖内置规则包**；新 `id` 的本地规则包会自动追加生效。

### 2. 热重载与按需同步（默认完全离线）

AeroTest 默认**完全离线运行**，不会在后台自动访问外网拉取规则。

- 查看当前生效规则包：
  ```bash
  curl -s http://127.0.0.1:9527/api/v1/quirks
  ```
- 按机型与系统版本查询命中的兼容规则：
  ```bash
  curl -s "http://127.0.0.1:9527/api/v1/quirks/match?platform=android&brand=xiaomi&model=23116PN5BC&os=14"
  ```
- 热重载本地 `~/.aerotest/quirks/` 目录：
  ```bash
  curl -s -X POST http://127.0.0.1:9527/api/v1/quirks/reload
  ```
- 显式从指定 URL 同步单个规则包并立即热重载（仅允许公开 `http/https` 地址、体积 `<= 2MB` 且严格校验 JSON Schema 合法性）：
  ```bash
  curl -s -X POST http://127.0.0.1:9527/api/v1/quirks/reload \
    -H "Content-Type: application/json" \
    -d '{"syncUrl":"https://raw.githubusercontent.com/yingshuaichen/aerotest/main/device-quirks/android-xiaomi-hyperos.json"}'
  ```

---

## 规则包字段说明

每份规则包为一个遵循 [`schema.json`](./schema.json) 的 JSON 对象：

- `id`：规则包唯一标识（仅允许小写字母、数字、`.`、`_`、`-`，且与文件名一致）；
- `name`：可读名称；
- `version`：规则包语义化版本（如 `1.0.0`）；
- `platform`：目标平台（`android` / `ios` / `harmonyos`）；
- `brands`：匹配的品牌别名列表（大小写不敏感）；
- `models`：可选，匹配的机型型号或前缀列表（支持尾部 `*` 通配，如 `23116*`）；
- `osVersionPrefix`：可选，系统版本前缀列表（如 `["14", "15"]` 或 `["17.", "18.", "26."]`）；
- `popupMatchers`：系统弹窗自动识别与处理规则（标题/文案正则、按钮文案候选、处理动作、所属包名）；
- `recommendedStream`：推荐投屏参数（`maxSize`、`maxFps`、`bitRateKbps`、`codec`、`audio`、`notes`）；
- `notes`：真机接入、USB 调试、黑屏规避等实操注意事项；
- `rules`：可选，当同一规则包需要细分为多条子规则（例如区分不同子品牌或系统大版本）时使用。

---

## 如何提交新机型规则 PR

欢迎社区共同维护真机兼容经验！提交 PR 请按以下步骤操作：

1. Fork [yingshuaichen/aerotest](https://github.com/yingshuaichen/aerotest) 仓库；
2. 在 `device-quirks/` 下新增或更新对应的 `<platform>-<vendor>.json` 文件，确保字段符合 `schema.json`；
3. 如新增了规则包文件，同步更新 `index.json` 中的条目；
4. 将新规则文件复制到本机 `~/.aerotest/quirks/`，调用 `POST /api/v1/quirks/reload` 与 `GET /api/v1/quirks/match` 实测匹配命中情况；
5. 在 PR 描述中注明已验证的机型型号、系统/ROM 版本号以及触发弹窗的场景，提交 Pull Request 即可。
