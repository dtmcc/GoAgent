package main

import (
	"GoAgent/consts"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	einoai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/joho/godotenv"
)

var runner compose.Runnable[string, *schema.Message]

func init() {
	ctx := context.Background()
	godotenv.Load()

	cm, err := einoai.NewChatModel(ctx, &einoai.ChatModelConfig{
		APIKey:  strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")),
		Model:   consts.DeepSeekModelFlash,
		BaseURL: consts.DeepSeekBaseURL,
	})
	if err != nil {
		log.Fatal(err)
	}

	chain := compose.NewChain[string, *schema.Message]()
	chain.AppendLambda(compose.InvokableLambda(func(ctx context.Context, input string) (output []*schema.Message, err error) {
		return []*schema.Message{
			schema.SystemMessage("你是一个专业的Go语言学习教练"),
			schema.UserMessage(input),
		}, nil
	}))
	chain.AppendChatModel(cm)

	runner, err = chain.Compile(ctx)
	if err != nil {
		log.Fatal(err)
	}
}

func writeSSE(w io.Writer, event string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		b = []byte(`{"message":"encode error"}`)
	}
	fmt.Fprintf(w, "event %s \n data %s \n", event, b)
}

func sseHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		http.Error(w, "参数缺失", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "当前 ResponseWriter 不支持 flusher", http.StatusInternalServerError)
		return
	}

	writeSSE(w, "ready", map[string]any{})
	flusher.Flush()

	stream, err := runner.Stream(r.Context(), q)
	if err != nil {
		writeSSE(w, "error", map[string]string{"message": err.Error()})
		flusher.Flush()
		log.Fatal(err)
	}
	defer stream.Close()

	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			writeSSE(w, "done", map[string]string{"status": "ok"})
			flusher.Flush()
			return
		}
		if err != nil {
			writeSSE(w, "error", map[string]string{"message": err.Error()})
			flusher.Flush()
			return
		}
		if chunk.Content == "" {
			continue
		}
		writeSSE(w, "delta", map[string]string{"content": chunk.Content})
		flusher.Flush()
	}

}

func main() {
	http.HandleFunc("/chat/stream", sseHandler)
	fmt.Println("SSE 服务监听：8080")
	fmt.Println("测试：curl -N 'http://Localhost:8080/chat/stream?q=Gointerface是啥,回复50字内'")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
