package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2aclient"
	"github.com/a2aproject/a2a-go/a2aclient/agentcard"
	"github.com/charmbracelet/glamour"
	"github.com/chzyer/readline"
)

const (
	colorReset  = "\033[0m"
	colorBold   = "\033[1m"
	colorCyan   = "\033[36m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorBlue   = "\033[34m"
	colorMagenta = "\033[35m"
	colorGray   = "\033[90m"
	colorRed    = "\033[31m"
)

func color(c, s string) string {
	return c + s + colorReset
}

var version = "dev"

var cardURL = flag.String("card-url", "http://127.0.0.1:9000", "Base URL of AgentCard server.")

func printCard(card *a2a.AgentCard) {
	fmt.Println(color(colorBold+colorCyan, "Connected to agent:"))
	fmt.Printf("  Name:     %s\n", color(colorBold, card.Name))
	fmt.Printf("  Version:  %s\n", card.Version)
	fmt.Printf("  URL:      %s\n", color(colorBlue, card.URL))
	fmt.Printf("  Protocol: %s\n", card.ProtocolVersion)
	if card.Description != "" {
		fmt.Printf("  Desc:     %s\n", card.Description)
	}
	if card.Provider != nil {
		fmt.Printf("  Provider: %s (%s)\n", card.Provider.Org, card.Provider.URL)
	}
	caps := []string{}
	if card.Capabilities.Streaming {
		caps = append(caps, "streaming")
	}
	if card.Capabilities.PushNotifications {
		caps = append(caps, "push-notifications")
	}
	if card.Capabilities.StateTransitionHistory {
		caps = append(caps, "state-transition-history")
	}
	if len(caps) > 0 {
		fmt.Printf("  Caps:     %s\n", color(colorGreen, strings.Join(caps, ", ")))
	}
	if len(card.Skills) > 0 {
		fmt.Printf("  Skills:\n")
		for _, s := range card.Skills {
			fmt.Printf("    - %s: %s\n", color(colorYellow, s.Name), s.Description)
		}
	}
}

func printParts(parts a2a.ContentParts, indent string) {
	for _, p := range parts {
		switch v := p.(type) {
		case a2a.TextPart:
			fmt.Printf("%s%s\n", indent, v.Text)
		case *a2a.TextPart:
			fmt.Printf("%s%s\n", indent, v.Text)
		case a2a.DataPart:
			fmt.Printf("%s%s\n", indent, color(colorGray, fmt.Sprintf("[data] %v", v.Data)))
		case *a2a.DataPart:
			fmt.Printf("%s%s\n", indent, color(colorGray, fmt.Sprintf("[data] %v", v.Data)))
		case a2a.FilePart:
			fmt.Printf("%s%s\n", indent, color(colorGray, fmt.Sprintf("[file] %v", v.File)))
		case *a2a.FilePart:
			fmt.Printf("%s%s\n", indent, color(colorGray, fmt.Sprintf("[file] %v", v.File)))
		default:
			fmt.Printf("%s%v\n", indent, p)
		}
	}
}

func renderMarkdown(text string) string {
	out, err := glamour.Render(text, "dark")
	if err != nil {
		return text
	}
	return out
}

func printArtifactParts(parts a2a.ContentParts, indent string) {
	for _, p := range parts {
		switch v := p.(type) {
		case a2a.TextPart:
			fmt.Print(renderMarkdown(v.Text))
		case *a2a.TextPart:
			fmt.Print(renderMarkdown(v.Text))
		default:
			printParts(a2a.ContentParts{p}, indent)
		}
	}
}

func printEvent(event a2a.Event) {
	fmt.Print("--- event ----\n")

	switch e := event.(type) {
	case *a2a.Message:
		fmt.Printf("  %s role=%s\n", color(colorGreen, "[message]"), e.Role)
		printParts(e.Parts, "")

	case *a2a.Task:
		fmt.Printf("%s id=%s  state=%s\n", color(colorBlue, "[task]"), e.ID, color(colorCyan, string(e.Status.State)))
		if e.Status.Message != nil {
			printParts(e.Status.Message.Parts, "- status: ")
		}
		for i, msg := range e.History {
			fmt.Printf("%s role=%s\n", color(colorGray, fmt.Sprintf("[history %d]", i)), msg.Role)
			printParts(msg.Parts, "")
		}
		for _, art := range e.Artifacts {
			fmt.Printf("%s id=%s\n", color(colorMagenta, "[artifact]"), art.ID)
			printArtifactParts(art.Parts, "")
		}

	case *a2a.TaskStatusUpdateEvent:
		fmt.Printf("%s state=%s  final=%v\n", color(colorYellow, "[status]"), color(colorCyan, string(e.Status.State)), e.Final)
		if e.Status.State == a2a.TaskStateInputRequired {
			fmt.Println(color(colorRed+colorBold, "[agent is waiting for your input]"))
		}
		if e.Status.Message != nil {
			printParts(e.Status.Message.Parts, "")
		}

	case *a2a.TaskArtifactUpdateEvent:
		art := e.Artifact
		fmt.Printf("%s id=%s  append=%v  last=%v\n", color(colorMagenta, "[artifact]"), art.ID, e.Append, e.LastChunk)
		printArtifactParts(art.Parts, "")

	default:
		fmt.Printf("  %+v\n", event)
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}

	flag.Parse()
	ctx := context.Background()

	card, err := agentcard.DefaultResolver.Resolve(ctx, *cardURL)
	if err != nil {
		log.Printf("Agent card not found at well-known path, trying raw URL: %v", err)
		card, err = agentcard.DefaultResolver.Resolve(ctx, *cardURL, agentcard.WithPath(""))
		if err != nil {
			log.Fatalf("Failed to resolve agent card: %v", err)
		}
	}

	printCard(card)

	client, err := a2aclient.NewFromCard(ctx, card)
	if err != nil {
		log.Fatalf("Failed to create client: %v", err)
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("Failed to get home directory: %v", err)
	}
	historyFile := filepath.Join(homeDir, ".a2a-cli-history")
	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "> ",
		HistoryFile:     historyFile,
		InterruptPrompt: "^C",
		EOFPrompt:       "/exit",
	})
	if err != nil {
		log.Fatalf("Failed to init readline: %v", err)
	}
	defer rl.Close()

	var taskID a2a.TaskID
	var contextID string
	for {
		fmt.Println()
		input, err := rl.Readline()
		if err == readline.ErrInterrupt || err == io.EOF {
			break
		}
		if err != nil {
			log.Printf("Error reading input: %v", err)
			break
		}
		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}
		if input == "/exit" || input == "/quit" {
			break
		}
		if input == "/help" {
			fmt.Println(color(colorBold+colorCyan, "Available commands:"))
			fmt.Printf("  %-14s %s\n", color(colorYellow, "/help"), "Show this help message")
			fmt.Printf("  %-14s %s\n", color(colorYellow, "/status"), "Show current task ID and context ID")
			fmt.Printf("  %-14s %s\n", color(colorYellow, "/new-chat"), "Start a new chat (reset task ID and context ID)")
			fmt.Printf("  %-14s %s\n", color(colorYellow, "/exit / /quit"), "Exit the CLI")
			continue
		}
		if input == "/status" {
			tid := string(taskID)
			if tid == "" {
				tid = color(colorGray, "(none)")
			}
			cid := contextID
			if cid == "" {
				cid = color(colorGray, "(none)")
			}
			fmt.Printf("  Task ID:    %s\n", color(colorCyan, tid))
			fmt.Printf("  Context ID: %s\n", color(colorCyan, cid))
			continue
		}
		if input == "/new-chat" {
			taskID = ""
			contextID = ""
			fmt.Println(color(colorGreen, "New chat started. Task ID and context ID have been reset."))
			continue
		}

		msg := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: input})
		msg.TaskID = taskID
		msg.ContextID = contextID

		for event, err := range client.SendStreamingMessage(ctx, &a2a.MessageSendParams{Message: msg}) {
			if err != nil {
				log.Printf("Error: %v", err)
				break
			}
			// capture task/context IDs from the first response to continue the thread
			switch e := event.(type) {
			case *a2a.Message:
				if contextID == "" && e.ContextID != "" {
					contextID = e.ContextID
				}
				if taskID == "" && e.TaskID != "" {
					taskID = e.TaskID
				}
			case *a2a.Task:
				if contextID == "" {
					contextID = e.ContextID
				}
				if taskID == "" {
					taskID = e.ID
				}
			case *a2a.TaskStatusUpdateEvent:
				if contextID == "" {
					contextID = e.ContextID
				}
				if taskID == "" {
					taskID = e.TaskID
				}
				if e.Status.State.Terminal() {
					taskID = ""
				}
			case *a2a.TaskArtifactUpdateEvent:
				if contextID == "" {
					contextID = e.ContextID
				}
				if taskID == "" {
					taskID = e.TaskID
				}
			}
			printEvent(event)
		}
	}
}
