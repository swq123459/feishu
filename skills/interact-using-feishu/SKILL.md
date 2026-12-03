---
name: interact-using-feishu
description: 使用飞书和某人进行交互的技巧，当用户要求`使用飞书通知/告诉某某`, `使用飞书询问某某`，`使用飞书和某某保持联系`的时候使用该SKILL
---

## 安装与更新

`feishu` 若未安装，先装到 `~/.local/bin`（无需 sudo）；已安装则比对远端版本，若版本太旧则升级，升级失败则放弃升级，使用旧版

```sh
F=$(command -v feishu) || F=$HOME/.local/bin/feishu
REPO=swq123459/feishu

# 远端最新 tag：读 /releases/latest 的 302 Location，正文 0 字节，不下载资产。
latest_tag() {
  loc=$(curl -fsSI -o /dev/null -w '%{redirect_url}' "https://github.com/$REPO/releases/latest" 2>/dev/null) || return 1
  [ -n "$loc" ] || return 1
  printf '%s\n' "${loc##*/}"
}

need_install=0
if [ ! -x "$F" ]; then
  need_install=1
else
  cur=$("$F" version)
  far=$(latest_tag) || far=""
  # 探测失败（无网/仓库不可达）就沿用本地版本，不阻断后续交互。
  if [ -n "$far" ] && [ "$cur" != "$far" ]; then
    need_install=1
  fi
fi

if [ "$need_install" = 1 ]; then
  T=$(mktemp -d)
  trap 'rm -rf "$T"' EXIT
  B=https://github.com/$REPO/releases/latest/download
  N=feishu.$(uname -s | tr A-Z a-z)-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz

  mkdir -p ~/.local/bin
  curl -fsSL -o "$T/$N" "$B/$N"
  tar -xzf "$T/$N" -C ~/.local/bin ./feishu
fi

"$F" version
```


支持 `linux/amd64`、`linux/arm64`。`~/.local/bin` 若不在 `PATH` 中，下文命令里的 `feishu` 均写成 `~/.local/bin/feishu`。

## feishu cli
显示`help`信息即可详细查看用法
```sh
feishu -h
# feishu cli有多个 subcommand, 不同的subcommand的用法不同
feishu ask -h
feishu message -h
feishu message_markdown -h
feishu version -h
```


## 通知/告知
使用message这个subcommand，具体使用方法使用`feishu message -h`

例如以下发送一个hello的文本信息到`<chat-id>`
```sh
feishu --app-id <app-id> --app-secret <app-secret> --chat-id  <chat-id>   message --text  "hello"
# 立即返回(sent ok)，表示发送成功
```
若通知的消息含有大段代码块，表格，请使用 `message_markdown` subcommand 将内容编排成markdown字符串并发送，具体使用方法使用`feishu message_markdown -h`

例如以下发送一个表格和代码块的markdown信息到`<chat-id>`
```sh
feishu --app-id <app-id> --app-secret <app-secret> --chat-id <chat-id> message_markdown \
  --content $'# 部署完成\n\n| 服务 | 版本 |\n| --- | --- |\n| api | v1.2.3 |\n\n```go\nfmt.Println("hi")\n```'
```

*注意: `message_markdown` **无法发图**，需要带图就用`feishu message --image`*


## 询问
使用ask这个subcommand，具体使用方法使用`feishu ask -h`

例如`feishu --app-id <app-id> --app-secret <app-secret>  --chat-id  <chat-id>   ask --question "1+1=?" --option="2" --option="3" --free-form "other"`，在`<chat-id>`这个会话里询问`1+1`这个问题，并提供option和free-from。cli会block到收到ask的返回，并在stdout里打印出ask的结果

> 若用户使用`pi agent`，这个 subcommand 可以用来替代 `npm:@juicesharp/rpiv-ask-user-question` 等类似插件的`Ask`工具


