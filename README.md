# feishu

飞书（Feishu/Lark）消息与交互式问答 CLI。单文件静态二进制，
在任意环境（离线、容器、多平台）拷过去即可直接调用，**零安装、零网络依赖**。

它是 agent 与用户之间交互的桥梁，贯穿整个 agent 工作流：

- `feishu message` —— 发一条**一次性**纯文本信息给用户（可附带图片）。
- `feishu message_markdown` —— 以卡片 2.0 发一条 markdown 消息，完整渲染，排版由内容自身决定。
- `feishu ask` —— **询问用户并阻塞等待用户返回答案**（飞书交互卡片 + 长连接回调）。
- `feishu version` —— 打印当前版本号（纯本地，不访问网络）。

## 快速开始

### 下载预编译二进制（推荐）

到 [Releases](https://github.com/swq123459/feishu/releases) 下载对应平台归档，解压即用，无需 Go 环境：

```bash
# linux/amd64（arm64、windows 同理，文件名对应替换）
tar -xzf feishu.linux-amd64.tar.gz
./feishu version
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> message --text '你好'
```

每个 release 附带 `checksums.txt`，可用 `sha256sum -c` 校验完整性。

可用平台：`linux/amd64`、`linux/arm64`、`windows/amd64`、`windows/arm64`。

### 使用SKILL
```sh
npx -y skills add swq123459/feishu --skill interact-using-feishu -g
````

try
```
参考skill (npx -y skills add swq123459/feishu --skill interact-using-feishu -g), 使用飞书和我联系，联系方式
```json
{
    "me": {
        "app-id": "<APP_ID>",
        "app-secret": "<APP_SECRET>",
        "chat-id": "<CHAT_ID>"
    }
}
```
```

### 从源码构建

需要 Go 1.22+（含 spf13/cobra、Google uuid、larksuite oapi-sdk）。

```bash
# 静态编译（必须：避免依赖宿主 glibc，否则在较旧 Linux 上会报
# GLIBC_2.32/2.34 not found）。产物是零 glibc 依赖的单文件二进制。
CGO_ENABLED=0 go build -tags netgo -o feishu .
```

或交叉编译出多平台产物（同样静态、零 glibc 依赖）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags netgo -o feishu-linux-amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags netgo -o feishu-linux-arm64 .    # RK3588 等
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags netgo -o feishu.exe .
```

### 打发布包

`build-release.sh` 一次交叉编译全部平台并打成 release 归档（`dist/` 下，附 `checksums.txt`）：

```bash
./build-release.sh                          # 全部默认平台
PLATFORMS="linux/amd64" ./build-release.sh  # 只出单个平台
VERSION=v0.1.0 ./build-release.sh           # 指定版本号（默认取 git describe）
```

产物命名：`feishu.<goos>-<goarch>.tar.gz`（Windows 为 `.zip`）。

产物为自包含单文件，拷到目标环境直接运行。

### 输出约定（面向 agent）

本工具是为 AI agent 调用的，**stdout 默认保持干净**（`--log-level error`，可用的默认值），只输出结果行；SDK 日志默认不输出，仅在需要排障时通过 `--log-level info` 打开：

- `message` 成功：`sent ok`
- `ask` 成功发卡：`card sent, message_id=<id>`，用户作答后返回 `answer: <答案>`
- 错误：`feishu: <错误信息>`（走 stderr）

agent 只需解析上述固定前缀（如 `answer:` 后的内容）即可拿到结构化结果，无需过滤 SDK 日志。

### 配置

凭据全部通过**全局命令行参数**传入（不从环境变量读取）：

| 参数 | 说明 |
|------|------|
| `--app-id` | 飞书自建应用 App ID |
| `--app-secret` | 飞书自建应用 App Secret |
| `--chat-id` | 目标会话 ID |
| `--log-level` | 日志级别 `debug/info/warn/error`（默认 `error`） |

> 这些是**全局参数**，不属于任何子命令，放在子命令前或后均可解析。
>
> `--log-level` 默认 `error`，因此 agent 直接调用时 stdout 只保留结果行
> （`sent ok` / `card sent ...` / `answer:`）；排障时提高到 `info` 即可看到
> SDK 的 `client ready`、`connected to wss://...`、`event-dispatch is ready`
> 等日志。日志与结果一起走 stdout，未指定额外级别时（默认 `error`）不会产生噪音。

## 用法示例

### message —— 发一次性通知

**发送即完成，不等待回复。** 成功打印 `sent ok`。

```bash
# 全局参数 + 子命令（推荐）
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> message --text '任务已完成'

# 附带图片
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> message --text '结果截图' --image /path/pic.png
```

`--text` 必填。只需要纯文本时用这个子命令；需要 markdown 渲染（表格、代码块等）时用 `message_markdown`。

### message_markdown —— 以卡片 2.0 发 markdown

正文放进卡片 2.0 的 `markdown` 组件，支持标题、表格、代码块、分割线等完整语法。
只有一个参数 `--content`，排版完全由内容自身决定。
**不支持图片**（卡片只接受已上传的 `image_key`，不认本地路径与 URL）；需要带图请用 `message --image`。

```bash
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> message_markdown \
  --content $'# 部署完成\n\n| 服务 | 版本 |\n| --- | --- |\n| api | v1.2.3 |\n\n```go\nfmt.Println("hi")\n```'
```

### ask —— 提问并等待用户返回

发送一张交互式问题卡片，**阻塞等待**用户在飞书作答（无限等待，由宿主 agent 负责超时），拿到答案后打印 `answer: <答案>` 并结束。

```bash
# 给固定选项，用户可点选
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> ask \
  --question '你倾向用哪种方案？' \
  --option '方案A：改动小' \
  --option '方案B：性能好' \
  --option '方案C：可维护'

# 纯开放题（不传 --option），用户自由输入
./feishu --app-id <APP_ID> --app-secret <APP_SECRET> --chat-id <CHAT_ID> ask --question '请描述你遇到的问题'
```

### 交互行为

卡片上始终同时提供两条作答路径，互相独立，用户任选其一：

| 操作 | 行为 | CLI 返回 |
|------|------|---------|
| 点选固定选项 | 点击即提交；选中行蓝底高亮、按钮打勾置灰 | 立即返回该选项 |
| 输入框填写 + 点【提交】 | 提交自定义内容 | 返回输入内容 |
| 输入框留空 + 点【提交】 | toast 警告"请输入自定义内容" | 继续等待，不结束 |

参数说明：

- `--option`：固定选项，可多次传，用于让用户快速点选。
- `--free-form '...'`：输入框占位提示文案（可选，默认 `请输入答案`）。

## 使用约定（agent 场景）

- 需要用户做决定 / 反向提问 → 用 `ask`，拿到 `answer:` 即用户的答复。
- 只需单方向通知、无需回复 → 用 `message`；内容含表格/代码块 → 用 `message_markdown`。
- `ask` 会阻塞直到用户作答才返回，超时由宿主 agent 调用时自带控制。

## 版本

```bash
feishu version      # 裸版本号，如 v0.2.0（源码直编时为 dev）
feishu --version    # 同 cobra 默认格式：feishu version v0.2.0
```

`version` 是纯本地命令，**不访问网络**，因此可在离线、容器、内网环境随意调用。
版本号由 `build-release.sh` 在编译时通过 `-ldflags "-X main.version=..."` 注入，
源码里的零值 `dev` 只在直接 `go build` 时出现。默认取 `git describe --tags`，也可显式指定：

```bash
VERSION=v0.2.0 ./build-release.sh
```

是否有新版本由**调用方**决定。当前发布在 GitHub Releases，探测最新 tag 只需读
`/releases/latest` 的 302 `Location`，正文 0 字节，不用 token 也不受 API 限流影响：

```bash
curl -fsSI -o /dev/null -w '%{redirect_url}' https://github.com/swq123459/feishu/releases/latest
# https://github.com/swq123459/feishu/releases/tag/v0.2.0
```

完整安装/更新流程见 [`skills/interact-using-feishu/SKILL.md`](skills/interact-using-feishu/SKILL.md)。
把探测放在调用方而不是二进制里的原因：发布渠道一旦从 GitHub 换到别处，只需改 skill，不用重新发版。

## 多卡片隔离

每次 `ask` 都会生成并注入一个 `request_id`，CLI 只接收**本卡片**的回调。
**多个 agent / 进程可同时对同一飞书应用发起多个 `ask`，各收各的答案，互不串台。**

## 前置条件（`ask` 依赖长连接回调）

`ask` 依赖 WebSocket 长连接接收卡片交互回调，需满足：

1. 应用为**企业自建应用**（长连接仅支持自建应用）。
2. 开放平台【事件订阅】添加事件：`卡片回传交互`（`card.action.trigger`），订阅方式选**「使用长连接接收事件」**。
3. 运行环境可访问公网以建立 WebSocket。
4. 机器人需在目标群里，且卡片为共享卡片（已设 `update_multi: true`）。

> 未配置长连接或未订阅该事件时，用户点击不会有回调，`ask` 会一直等待下去，需由宿主 agent 从外部中断。

`feishu message` 不依赖长连接配置，可直接使用。

## 技术栈

- CLI：`github.com/spf13/cobra`（子命令 + 持久化全局参数）
- 飞书 SDK：`github.com/larksuite/oapi-sdk-go/v3`（官方，内置令牌管理与 WS 长连接）
- UUID：`github.com/google/uuid`