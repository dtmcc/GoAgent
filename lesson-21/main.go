package main

import (
	"GoAgent/consts"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	einoai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/joho/godotenv"
)

type startKey struct {
	Name string
}

func main() {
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
	}), compose.WithNodeName("user_input"))

	chain.AppendChatModel(cm, compose.WithNodeName("chat_model"))

	handler := callbacks.NewHandlerBuilder().
		OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
			log.Printf("OnStartFn: %s %s ", info.Name, info.Component)
			return context.WithValue(ctx, startKey{Name: info.Name}, time.Now())
		}).
		OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
			if start, ok := ctx.Value(startKey{Name: info.Name}).(time.Time); ok {
				log.Printf("OnEndFn: %s %s 耗时 %s", info.Name, info.Component, time.Since(start))
			}
			return ctx
		}).
		OnErrorFn(func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			log.Printf("OnErrorFn: %s %s %s", info.Name, info.Component, err)
			return ctx
		}).
		Build()

	runner, err := chain.Compile(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// 全局注册 后续所有的invoke都生效
	// callbacks.AppendGlobalHandlers(handler)

	// 局部注入 仅当前 invoke生效
	result, err := runner.Invoke(ctx, "Go的 interface如何理解 简述50字内", compose.WithCallbacks(handler))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result)
}
