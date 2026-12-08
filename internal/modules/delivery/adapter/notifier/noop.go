package notifier

import (
	"context"
	"sync"

	"github.com/yi-nology/octopus-v2/internal/modules/delivery/port"
)

type Noop struct {
	mu     sync.Mutex
	Sent   []port.Message
	Config []map[string]any
	Result port.Result
	Err    error
}

func NewNoop() *Noop { return &Noop{Result: port.Result{StatusCode: 200}} }

func (n *Noop) Send(_ context.Context, _ string, config map[string]any, msg port.Message) (port.Result, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Sent = append(n.Sent, msg)
	n.Config = append(n.Config, config)
	return n.Result, n.Err
}

func (n *Noop) Reset() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Sent = nil
	n.Config = nil
	n.Err = nil
	n.Result = port.Result{StatusCode: 200}
}

func (n *Noop) Count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.Sent)
}
