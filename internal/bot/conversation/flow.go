package conversation

import "context"

type Flow interface {
	Name() FlowName
	InitialState() State
	Start(ctx context.Context, flowCtx *Context, event Event) error
	Handle(ctx context.Context, flowCtx *Context, event Event) error
	Cancel(ctx context.Context, flowCtx *Context, event Event) error
}
