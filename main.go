package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/google/uuid"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/larksuite/oapi-sdk-go/v3/ws"
)

type config struct {
	appID     string
	appSecret string
	chatID    string
	logLevel  string
}

// levelLogger is a larkcore.Logger whose verbosity is controlled by the CLI's
// --log-level flag (default "error"). It forwards filtered lines to stdout,
// so bumping the flag to info/debug reveals the SDK's traffic without forcing
// the agent-facing default run to emit noise.
type levelLogger struct {
	out      *log.Logger
	minLevel int // ordinal: debug=1 info=2 warn=3 error=4
}

// version is injected at build time via -ldflags "-X main.version=...";
// it stays "dev" for a plain `go build`.
var version = "dev"

// appLogger is the process-wide SDK logger. Its verbosity is set once from
// the --log-level flag at startup (setLogLevel); every lark/ws/dispatcher
// surface references it directly instead of threading it through call sites.
var appLogger = newLevelLogger("error", log.New(os.Stdout, "", log.LstdFlags))

func setLogLevel(level string) {
	appLogger = newLevelLogger(level, log.New(os.Stdout, "", log.LstdFlags))
}

func newLevelLogger(level string, out *log.Logger) *levelLogger {
	min := errorOrd
	switch strings.ToLower(level) {
	case "debug":
		min = debugOrd
	case "info":
		min = infoOrd
	case "warn":
		min = warnOrd
	case "error":
		min = errorOrd
	}
	return &levelLogger{out: out, minLevel: min}
}

// constructDispatcher builds the event dispatcher and wires its logger to
// the global appLogger. NewEventDispatcher prints an "event-dispatch is
// ready" line synchronously from an unfiltered internal logger during
// construction (no hook lets us inject before that line). When --log-level
// hides info, suppress that one line by temporarily pointing os.Stdout at
// the OS null device for the constructor call; otherwise it is printed and
// the dispatcher's logging is handed over to appLogger.
func constructDispatcher() *dispatcher.EventDispatcher {
	lgr := appLogger
	if lgr.minLevel <= infoOrd {
		d := dispatcher.NewEventDispatcher("", "")
		d.Config.Logger = lgr
		return d
	}
	stdout := os.Stdout
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		// The redirect (and thus one info line) is best-effort; still return a
		// dispatcher wired to the logger so the program keeps working.
		d := dispatcher.NewEventDispatcher("", "")
		d.Config.Logger = lgr
		return d
	}
	os.Stdout = null
	d := dispatcher.NewEventDispatcher("", "")
	os.Stdout = stdout
	_ = null.Close()
	d.Config.Logger = lgr
	return d
}

const (
	debugOrd = 1
	infoOrd  = 2
	warnOrd  = 3
	errorOrd = 4
)

func (l *levelLogger) Debug(_ context.Context, args ...interface{}) {
	if l.minLevel <= debugOrd {
		l.out.Print(append([]interface{}{"[DEBUG] "}, args...))
	}
}

func (l *levelLogger) Info(_ context.Context, args ...interface{}) {
	if l.minLevel <= infoOrd {
		l.out.Print(append([]interface{}{"[INFO] "}, args...))
	}
}

func (l *levelLogger) Warn(_ context.Context, args ...interface{}) {
	if l.minLevel <= warnOrd {
		l.out.Print(append([]interface{}{"[WARN] "}, args...))
	}
}

func (l *levelLogger) Error(_ context.Context, args ...interface{}) {
	if l.minLevel <= errorOrd {
		l.out.Print(append([]interface{}{"[ERROR] "}, args...))
	}
}

func newClient(cfg config) *lark.Client {
	return lark.NewClient(cfg.appID, cfg.appSecret,
		lark.WithLogger(appLogger),
	)
}

// sendTextMsg sends a plain-text message via the SDK (token handled internally).
func sendTextMsg(cfg config, content string) error {
	client := newClient(cfg)
	textBody, _ := json.Marshal(map[string]string{"text": content})
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("chat_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(cfg.chatID).
			MsgType("text").
			Content(string(textBody)).
			Build()).
		Build()
	resp, err := client.Im.V1.Message.Create(context.Background(), req)
	if err != nil {
		return fmt.Errorf("send text failed: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("send text failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

// sendPostMsg sends a plain-text post message, optionally followed by an
// image. Only used when an image has to be attached to a text body.
func sendPostMsg(cfg config, content, imagePath string) error {
	client := newClient(cfg)

	elements := []map[string]interface{}{{"tag": "text", "text": content}}

	// Optionally attach an image.
	if imagePath != "" {
		imageKey, err := uploadImage(client, imagePath)
		if err != nil {
			return err
		}
		elements = append(elements, map[string]interface{}{"tag": "img", "image_key": imageKey})
	}

	postBody := map[string]interface{}{
		"zh_cn": map[string]interface{}{
			"title":   "",
			"content": [][]map[string]interface{}{elements},
		},
	}
	bodyJSON, _ := json.Marshal(postBody)

	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("chat_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(cfg.chatID).
			MsgType("post").
			Content(string(bodyJSON)).
			Build()).
		Build()
	resp, err := client.Im.V1.Message.Create(context.Background(), req)
	if err != nil {
		return fmt.Errorf("send post failed: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("send post failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

// sendCardMsg sends an interactive message (card JSON, schema 2.0).
func sendCardMsg(cfg config, card interface{}) error {
	client := newClient(cfg)
	bodyJSON, _ := json.Marshal(card)
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("chat_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(cfg.chatID).
			MsgType("interactive").
			Content(string(bodyJSON)).
			Build()).
		Build()
	resp, err := client.Im.V1.Message.Create(context.Background(), req)
	if err != nil {
		return fmt.Errorf("send card failed: %w", err)
	}
	if resp.Code != 0 {
		return fmt.Errorf("send card failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	if resp.Data != nil && resp.Data.MessageId != nil {
		appLogger.Info(context.Background(), "card sent, message_id="+*resp.Data.MessageId)
	}
	return nil
}

// markdownCard builds a card 2.0 message whose body is a single markdown
// component. Layout is entirely up to the caller's markdown content.
func markdownCard(content string) map[string]interface{} {
	return map[string]interface{}{
		"schema": "2.0",
		"config": map[string]interface{}{"wide_screen_mode": true, "update_multi": true},
		"body": map[string]interface{}{
			"elements": []interface{}{
				map[string]interface{}{"tag": "markdown", "content": content},
			},
		},
	}
}

// uploadImage uploads an image via the SDK and returns its image_key.
func uploadImage(client *lark.Client, imagePath string) (string, error) {
	f, err := os.Open(imagePath)
	if err != nil {
		return "", fmt.Errorf("open image failed: %w", err)
	}
	defer f.Close()

	req := larkim.NewCreateImageReqBuilder().
		Body(larkim.NewCreateImageReqBodyBuilder().
			ImageType("message").
			Image(f).
			Build()).
		Build()
	resp, err := client.Im.V1.Image.Create(context.Background(), req)
	if err != nil {
		return "", fmt.Errorf("upload image failed: %w", err)
	}
	if resp.Code != 0 {
		return "", fmt.Errorf("upload image failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	if resp.Data == nil || resp.Data.ImageKey == nil {
		return "", fmt.Errorf("upload image failed: empty image_key")
	}
	return *resp.Data.ImageKey, nil
}

// ---- ask: interactive card + long-connection answer -------

// callbackRequestID extracts the request_id a callback refers to, matching
// Python's _callback_request_id semantics: option clicks carry it in
// action.value; editor submits put it in the form_value key "answer__<rid>".
func callbackRequestID(action *callback.CallBackAction) string {
	if action.Value != nil {
		if v, ok := action.Value["request_id"].(string); ok && v != "" {
			return v
		}
	}
	if len(action.FormValue) > 0 {
		for name := range action.FormValue {
			if strings.HasPrefix(name, "answer__") {
				rest := strings.TrimPrefix(name, "answer__")
				return strings.Split(rest, "_")[0]
			}
		}
	}
	return ""
}

// editorAnswer returns the value of the editor input whose key is
// "answer__<request_id>". Empty string when absent.
func editorAnswer(formValue map[string]interface{}, requestID string) string {
	for name, v := range formValue {
		if name == "answer__"+requestID {
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return ""
}

// splitOption splits "标题：描述" on the first full-width colon.
func splitOption(opt string) (string, string) {
	if idx := strings.Index(opt, "："); idx >= 0 {
		return strings.TrimSpace(opt[:idx]), strings.TrimSpace(opt[idx+len("："):])
	}
	if idx := strings.Index(opt, ":"); idx >= 0 {
		return strings.TrimSpace(opt[:idx]), strings.TrimSpace(opt[idx+len(":"):])
	}
	return strings.TrimSpace(opt), ""
}

// optionRow builds one selectable option row (marker button + text).
func optionRow(i int, opt, requestID string, selected bool) map[string]interface{} {
	title, desc := splitOption(opt)
	value := map[string]interface{}{"kind": "option", "answer": opt, "request_id": requestID}
	button := map[string]interface{}{
		"tag":   "button",
		"text":  map[string]interface{}{"tag": "plain_text", "content": "＋"},
		"type":  "default",
		"value": value,
	}
	if selected {
		button["text"] = map[string]interface{}{"tag": "plain_text", "content": "✓"}
		button["type"] = "primary"
		button["disabled"] = true
	}
	bg := "default"
	if selected {
		bg = "blue"
	}
	return map[string]interface{}{
		"tag":              "column_set",
		"flex_mode":        "none",
		"background_style": bg,
		"columns": []interface{}{
			map[string]interface{}{
				"tag": "column", "width": "auto_size", "vertical_align": "center",
				"elements": []interface{}{button},
			},
			map[string]interface{}{
				"tag": "column", "width": "weighted", "weight": 1, "vertical_align": "center",
				"elements": []interface{}{
					map[string]interface{}{"tag": "markdown", "content": fmt.Sprintf("**%s**\n%s", title, desc)},
				},
			},
		},
	}
}

// quizCard builds the card 2.0 structure with options + editor.
func quizCard(question string, options []string, placeholder, requestID string) map[string]interface{} {
	elements := []interface{}{
		map[string]interface{}{"tag": "markdown", "content": fmt.Sprintf("**%s**", question)},
	}
	for i, opt := range options {
		elements = append(elements, optionRow(i, opt, requestID, false))
	}
	if len(options) == 0 {
		elements = append(elements, map[string]interface{}{"tag": "markdown", "content": "无固定选项，请在下方输入。"})
	}
	elements = append(elements,
		map[string]interface{}{
			"tag":  "form",
			"name": "ff_form__" + requestID,
			"elements": []interface{}{
				map[string]interface{}{"tag": "input", "name": "answer__" + requestID, "placeholder": map[string]interface{}{"tag": "plain_text", "content": placeholder}},
				map[string]interface{}{"tag": "button", "text": map[string]interface{}{"tag": "plain_text", "content": "提交"}, "type": "primary", "form_action_type": "submit", "name": "ff_submit__" + requestID},
			},
		},
	)
	return map[string]interface{}{
		"schema": "2.0",
		"config": map[string]interface{}{"wide_screen_mode": true, "update_multi": true},
		"body":   map[string]interface{}{"elements": elements},
	}
}

// quizCardWithResult rebuilds the card highlighting the chosen option.
func quizCardWithResult(question string, options []string, requestID string, chosenIndex int) map[string]interface{} {
	elements := []interface{}{
		map[string]interface{}{"tag": "markdown", "content": fmt.Sprintf("**%s**", question)},
	}
	for i, opt := range options {
		elements = append(elements, optionRow(i, opt, requestID, i == chosenIndex))
	}
	return map[string]interface{}{
		"schema": "2.0",
		"config": map[string]interface{}{"wide_screen_mode": true, "update_multi": true},
		"body":   map[string]interface{}{"elements": elements},
	}
}

// ask sends a quiz card and blocks until the user answers via the
// WebSocket long-connection callback.
func ask(cfg config, question string, options []string, placeholder string) (string, error) {
	requestID := uuid.NewString()

	// Send the interactive card.
	if err := sendCardMsg(cfg, quizCard(question, options, placeholder, requestID)); err != nil {
		return "", err
	}

	// Collect the answer via the long-connection callback. Buffered so a
	// handler goroutine never blocks on the send (the SDK ACKs synchronously
	// only after the handler returns; blocking here would stall that ACK and
	// make the tap appear unresponsive).
	resultBox := make(chan string, 1)
	sendAnswer := func(a string) {
		select {
		case resultBox <- a:
		default:
		}
	}
	// NewEventDispatcher prints an "event-dispatch is ready" line synchronously
	// from an unfiltered internal logger during construction (no hook allows
	// injecting our levelLogger before that line is emitted). Suppress it only
	// when --log-level hides info, by temporarily pointing os.Stdout at the
	// OS null device for that single constructor call, then restore it. All
	// subsequent dispatcher logging goes through our levelLogger.
	eventDisp := constructDispatcher()
	eventDisp.OnP2CardActionTrigger(
		func(ctx context.Context, e *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
			if e.Event == nil || e.Event.Action == nil {
				return &callback.CardActionTriggerResponse{}, nil
			}
			// Ignore callbacks from cards sent by other requests.
			if callbackRequestID(e.Event.Action) != requestID {
				return &callback.CardActionTriggerResponse{}, nil
			}

			resp := &callback.CardActionTriggerResponse{
				Toast: &callback.Toast{Type: "success", Content: "已提交"},
			}
			// Option click resolves immediately.
			if v, ok := e.Event.Action.Value["kind"].(string); ok && v == "option" {
				answer := fmt.Sprint(e.Event.Action.Value["answer"])
				chosen := -1
				for i, o := range options {
					if o == answer {
						chosen = i
						break
					}
				}
				resp.Toast.Content = "已提交：" + answer
				resp.Card = &callback.Card{
					Type: "raw",
					Data: quizCardWithResult(question, options, requestID, chosen),
				}
				sendAnswer(answer)
				return resp, nil
			}
			// Editor submit.
			if len(e.Event.Action.FormValue) > 0 {
				text := editorAnswer(e.Event.Action.FormValue, requestID)
				if strings.TrimSpace(text) == "" {
					resp.Toast.Type = "warning"
					resp.Toast.Content = "请输入自定义内容后再提交"
					return resp, nil
				}
				resp.Toast.Content = "已提交：" + text
				sendAnswer(text)
				return resp, nil
			}
			return resp, nil
		},
	)

	wsClient := ws.NewClient(cfg.appID, cfg.appSecret,
		ws.WithEventHandler(eventDisp),
		ws.WithLogger(appLogger),
	)
	wsCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		if err := wsClient.Start(wsCtx); err != nil {
			// On failure, downstream will timeout waiting for the answer.
		}
	}()

	// Block until the user answers.
	return <-resultBox, nil
}

func main() {
	rootCmd := &cobra.Command{
		Use:               "feishu",
		Version:           version,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		Short:             "飞书消息与交互式问答 CLI",
		Long: "将飞书作为 agent 联系用户的通道：发一次性文本/富文本消息，" +
			"或发送一张交互式问题卡片并阻塞等待用户作答，返回答案。",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	var cfg config
	// Global flags: pinned to the root command and shared by all subcommands,
	// so they may be placed before or after the subcommand name.
	rootCmd.PersistentFlags().StringVar(&cfg.appID, "app-id", "", "飞书自建应用 App ID")
	rootCmd.PersistentFlags().StringVar(&cfg.appSecret, "app-secret", "", "飞书自建应用 App Secret")
	rootCmd.PersistentFlags().StringVar(&cfg.chatID, "chat-id", "", "目标会话 ID")
	rootCmd.PersistentFlags().StringVar(&cfg.logLevel, "log-level", "error", "日志级别：debug/info/warn/error（默认 error）")

	messageCmd := &cobra.Command{
		Use:   "message",
		Short: "发一条一次性纯文本消息（可附带图片）",
		Long: "发一条一次性纯文本消息给用户：--text 为正文，--image 存在的图片附在正文之后。" +
			"需要 markdown 渲染时改用 message_markdown 子命令。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateConfig(&cfg); err != nil {
				return err
			}
			setLogLevel(cfg.logLevel)
			text, _ := cmd.Flags().GetString("text")
			if text == "" {
				return fmt.Errorf("缺少 --text")
			}
			imagePath, _ := cmd.Flags().GetString("image")

			var err error
			if imagePath != "" {
				err = sendPostMsg(cfg, text, imagePath)
			} else {
				err = sendTextMsg(cfg, text)
			}
			if err != nil {
				return err
			}
			fmt.Println("sent ok")
			return nil
		},
	}
	messageCmd.Flags().String("text", "", "消息正文（必填）")
	messageCmd.Flags().String("image", "", "要附带的图片文件路径（可选）")
	rootCmd.AddCommand(messageCmd)

	markdownCmd := &cobra.Command{
		Use:   "message_markdown",
		Short: "以卡片 2.0 发一条 markdown 消息",
		Long: "以卡片 2.0 结构发送消息，正文为卡片内置 markdown 组件，" +
			"支持标题、表格、代码块、分割线等完整语法。排版完全由 --content 自身决定。\n\n" +
			"注意：本子命令无法发送图片（卡片只接受已上传的 image_key，不认本地路径与 URL）；" +
			"需要带图请用 message 子命令的 --image。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateConfig(&cfg); err != nil {
				return err
			}
			setLogLevel(cfg.logLevel)
			content, _ := cmd.Flags().GetString("content")
			if strings.TrimSpace(content) == "" {
				return fmt.Errorf("缺少 --content")
			}
			if err := sendCardMsg(cfg, markdownCard(content)); err != nil {
				return err
			}
			fmt.Println("sent ok")
			return nil
		},
	}
	markdownCmd.Flags().String("content", "", "markdown 正文（必填）")
	rootCmd.AddCommand(markdownCmd)

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "打印当前版本号",
		Long: "打印当前版本号（如 v0.2.0；未注入版本时输出 dev）。" +
			"是否为新版的判断由调用方（如 agent skill）自行探测远端，CLI 不访问网络。",
		RunE: func(cmd *cobra.Command, args []string) error {
			setLogLevel(cfg.logLevel)
			if len(args) > 0 {
				return fmt.Errorf("多余参数 %q（version 不接受位置参数）", args)
			}
			fmt.Println(version)
			return nil
		},
	}
	rootCmd.AddCommand(versionCmd)

	askCmd := &cobra.Command{
		Use:   "ask",
		Short: "发送交互式问题卡片并阻塞等待用户作答",
		Long: "在飞书里向用户发送一张交互式问题卡片，阻塞等待用户作答，" +
			"成功后打印答案并结束。用于 agent 需要向用户反向提问/征询意见的场景。",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateConfig(&cfg); err != nil {
				return err
			}
			setLogLevel(cfg.logLevel)
			question, _ := cmd.Flags().GetString("question")
			if question == "" {
				return fmt.Errorf("缺少 --question")
			}
			options, _ := cmd.Flags().GetStringArray("option")
			placeHolder, _ := cmd.Flags().GetString("free-form")
			answer, err := ask(cfg, question, options, placeHolder)
			if err != nil {
				return err
			}
			fmt.Printf("answer: %s\n", answer)
			return nil
		},
	}
	askCmd.Flags().String("question", "", "要询问用户的问题（必填）")
	askCmd.Flags().StringArray("option", nil, "固定选项，可多次传（内容含逗号也可）")
	askCmd.Flags().String("free-form", "请输入答案", "输入框占位提示文案")
	rootCmd.AddCommand(askCmd)

	rootCmd.SetOut(os.Stdout)
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "feishu:", err)
		os.Exit(1)
	}
}

// validateConfig checks that all credentials are provided on the command line.
func validateConfig(c *config) error {
	if c.appID == "" || c.appSecret == "" || c.chatID == "" {
		return fmt.Errorf("缺少 App ID / App Secret / 会话 ID（请通过全局 flag --app-id/--app-secret/--chat-id 指定）")
	}
	return nil
}
