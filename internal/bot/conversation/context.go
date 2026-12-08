package conversation

import "context"

type Context struct {
	manager *Manager
	key     SessionKey
	session *Session
}

func (c *Context) Session() *Session {
	return c.session
}

func (c *Context) Transition(ctx context.Context, state State, data any) error {
	session, err := c.manager.transition(ctx, c.key, c.session, state, data)
	if err != nil {
		return err
	}

	c.session = session
	return nil
}

func (c *Context) Complete(ctx context.Context) error {
	if err := c.manager.delete(ctx, c.key); err != nil {
		return err
	}

	c.session = nil
	return nil
}
