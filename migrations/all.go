package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"

	agentmysql "github.com/yi-nology/octopus-v2/internal/modules/agent/adapter/mysql"
	apikeymysql "github.com/yi-nology/octopus-v2/internal/modules/apikey/adapter/mysql"
	channelmysql "github.com/yi-nology/octopus-v2/internal/modules/channel/adapter/mysql"
	deliverymysql "github.com/yi-nology/octopus-v2/internal/modules/delivery/adapter/mysql"
	inboxmysql "github.com/yi-nology/octopus-v2/internal/modules/inbox/adapter/mysql"
	ingressmysql "github.com/yi-nology/octopus-v2/internal/modules/ingress/adapter/mysql"
	subscribermysql "github.com/yi-nology/octopus-v2/internal/modules/subscriber/adapter/mysql"
	templatemysql "github.com/yi-nology/octopus-v2/internal/modules/template/adapter/mysql"
)

func All() []*gormigrate.Migration {
	var out []*gormigrate.Migration
	out = append(out, channelmysql.Migrations()...)
	out = append(out, templatemysql.Migrations()...)
	out = append(out, deliverymysql.Migrations()...)
	out = append(out, ingressmysql.Migrations()...)
	out = append(out, agentmysql.Migrations()...)
	out = append(out, subscribermysql.Migrations()...)
	out = append(out, inboxmysql.Migrations()...)
	out = append(out, apikeymysql.Migrations()...)
	return out
}
