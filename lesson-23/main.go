package main

import (
	"GoAgent/consts"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	einoai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/joho/godotenv"
)

type SearchReq struct {
	Query string `json:"query" jsonschema:"required" jsonschema_description:"用户想学的关键词"`
	Stage string `json:"stage" jsonschema:"enum=basic,enum=intermediate,enum=advanced" jsonschema_description:"课程阶段，可空"`
}

type Course struct {
	Title  string `json:"title"`
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

type SearchResp struct {
	Items []Course `json:"items"`
}

func searchCourse(_ context.Context, req *SearchReq) (*SearchResp, error) {
	all := []Course{
		{"Go 基础入门", "basic", "补齐语法、切片、接口和错误处理"},
		{"Gin 框架实战", "basic", "学习 web 路由、中间件和参数绑定"},
		{"GORM 数据库操作", "intermediate", "把 Gin 接口接到真实数据库"},
		{"Eino ChatModel 入门", "intermediate", "理解模型调用、Message 和 Prompt"},
		{"Eino Agent + Tool 实战", "advanced", "让模型自己决定是否调用工具"},
	}

	q := strings.ToLower(req.Query)
	var hits []Course
	for _, course := range all {
		if req.Stage != course.Stage && req.Stage != "" {
			continue
		}

		text := strings.ToLower(course.Title + " " + course.Reason)
		if q == "" || strings.Contains(text, q) || strings.Contains(text, "gin") {
			hits = append(hits, course)
		}
	}
	return &SearchResp{Items: hits}, nil
}

func newCourseAgent(ctx context.Context) (adk.Agent, error) {
	godotenv.Load()

	cm, err := einoai.NewChatModel(ctx, &einoai.ChatModelConfig{
		APIKey:  strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")),
		Model:   consts.DeepSeekModelFlash,
		BaseURL: consts.DeepSeekBaseURL,
	})
	if err != nil {
		log.Fatal(err)
	}
	courseTool, err := utils.InferTool(
		"search_course",
		"检索 Go 学习课程。用户询问下一步学什么、学习路径、课程推荐时必须先调用本工具。",
		searchCourse,
	)
	if err != nil {
		log.Fatal(err)
	}
	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "go_coach",
		Description: "Go 学习问答、课程推荐、项目拆解",
		Instruction: "你是 Go 学习教练。回答先给结论，再给原因。涉及课程推荐时必须先调用 search_course，不要编造课程。",
		Model:       cm,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{
					courseTool,
				},
			},
		},
		MaxIterations: 8,
	})
}

func Ask(ctx context.Context, runner *adk.Runner, question string) (string, error) {
	return CollectFinalAnswer(runner.Query(ctx, question))
}

func AskWithMessages(ctx context.Context, runner *adk.Runner, messages []*schema.Message) (string, error) {
	return CollectFinalAnswer(runner.Run(ctx, messages))
}

func CollectFinalAnswer(iter *adk.AsyncIterator[*adk.AgentEvent]) (string, error) {
	var final string
	for event, ok := iter.Next(); ok; event, ok = iter.Next() {
		if event.Err != nil {
			return "", event.Err
		}
		if event.Action != nil && event.Action.Interrupted != nil {
			return "", fmt.Errorf("agent Interrupted %s", event.Action.Interrupted.Data)
		}
		if event.Output == nil || event.Output.MessageOutput == nil {
			continue
		}
		out := event.Output.MessageOutput
		msg, err := out.GetMessage()
		if err != nil {
			return "", fmt.Errorf("error %s", err.Error())
		}
		if msg == nil || msg.Content == "" {
			continue
		}
		if out.Role == schema.Assistant {
			final += msg.Content
		}
	}
	return final, nil
}

func PrintEvents(ctx context.Context, iter *adk.AsyncIterator[*adk.AgentEvent]) error {
	for event, ok := iter.Next(); ok; event, ok = iter.Next() {
		if event.Err != nil {
			return event.Err
		}
		if event.Action != nil && event.Action.Interrupted != nil {
			return fmt.Errorf("PrintEvents agent Interrupted %s", event.Action.Interrupted.Data)
		}
		if event.Output == nil || event.Output.MessageOutput == nil {
			continue
		}
		out := event.Output.MessageOutput
		if out.Role == schema.Tool {
			msg, err := out.GetMessage()
			if err != nil {
				return err
			}
			if msg != nil {
				fmt.Printf("\n[tool:%s]%s\n", out.ToolName, msg.Content)
			}
			continue
		}
		if out.Role == schema.Assistant {
			if out.IsStreaming && out.MessageStream != nil {
				for {
					chunk, err := out.MessageStream.Recv()
					if errors.Is(err, io.EOF) {
						break
					}
					if err != nil {
						out.MessageStream.Close()
						return err
					}
					fmt.Print(chunk.Content + chunk.ReasoningContent)
				}
				out.MessageStream.Close()
				continue
			}
		}
	}
	return nil
}

func chainRunner(ctx context.Context, agent adk.Agent) {
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: false,
	})

	answer, err := Ask(ctx, runner, "我刚学完Gin 推荐课程 ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Query：", answer, "\n==========================")

	messages := []*schema.Message{
		schema.UserMessage("我刚学完 Gin。"),
		schema.AssistantMessage("可以继续学习 GORM，把 web 接口接到数据库。", nil),
		schema.UserMessage("那我今天应该先做什么？"),
	}
	answer, err = AskWithMessages(ctx, runner, messages)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("RunWithMessages：", answer, "\n==========================")
}

func streamRunner(ctx context.Context, agent adk.Agent) {
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	err := PrintEvents(ctx, runner.Query(ctx, "Go 基础课程有哪些？"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println()
}

func main() {
	ctx := context.Background()

	agent, err := newCourseAgent(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// 非流式输出
	chainRunner(ctx, agent)

	// 流式输出
	streamRunner(ctx, agent)
}
