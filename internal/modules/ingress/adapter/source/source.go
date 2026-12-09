// Package source 将上游推送载荷解析为统一的 ingress Event。
// 解析在 host 侧完成（非 WASM）：入向 receive ABI 属后续批次。
package source

import (
	"fmt"
	"sort"
	"strings"

	"github.com/yi-nology/octopus-v2/internal/modules/ingress/domain"
	"github.com/yi-nology/octopus-v2/internal/modules/ingress/port"
)

// Parser 单个 source 的载荷解析器。
type Parser interface {
	Source() string
	Parse(raw []byte) (domain.Event, error)
}

// Registry 按 source 名分发；实现 port.SourceRegistry。
type Registry struct {
	items map[string]Parser
	order []string
}

var _ port.SourceRegistry = (*Registry)(nil)

func NewRegistry(parsers ...Parser) *Registry {
	r := &Registry{items: map[string]Parser{}}
	for _, p := range parsers {
		if _, ok := r.items[p.Source()]; ok {
			panic(fmt.Sprintf("duplicate source parser %q", p.Source()))
		}
		r.items[p.Source()] = p
		r.order = append(r.order, p.Source())
	}
	sort.Strings(r.order)
	return r
}

func (r *Registry) Get(source string) (port.SourceParser, bool) {
	p, ok := r.items[source]
	return p, ok
}

func (r *Registry) Sources() []string { return r.order }

func formatKV(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(m[k])
	}
	return b.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
