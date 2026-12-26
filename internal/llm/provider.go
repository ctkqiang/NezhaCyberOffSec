package llm

import "context"

type Request struct {
	System    string
	User      string
	MaxTokens int
}

type Response struct {
	Content string
	Model   string
}

type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}
