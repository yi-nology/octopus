package migrations

import (
	"github.com/go-gormigrate/gormigrate/v2"

	agentmysql "github.com/yi-nology/octopus/internal/modules/agent/adapter/mysql"
	apikeymysql "github.com/yi-nology/octopus/internal/modules/apikey/adapter/mysql"
	callbackmysql "github.com/yi-nology/octopus/internal/modules/callback/adapter/mysql"
	channelmysql "github.com/yi-nology/octopus/internal/modules/channel/adapter/mysql"
	deliverymysql "github.com/yi-nology/octopus/internal/modules/delivery/adapter/mysql"
	inboxmysql "github.com/yi-nology/octopus/internal/modules/inbox/adapter/mysql"
	ingressmysql "github.com/yi-nology/octopus/internal/modules/ingress/adapter/mysql"
	mediamysql "github.com/yi-nology/octopus/internal/modules/media/adapter/mysql"
	subscribermysql "github.com/yi-nology/octopus/internal/modules/subscriber/adapter/mysql"
	templatemysql "github.com/yi-nology/octopus/internal/modules/template/adapter/mysql"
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
	out = append(out, callbackmysql.Migrations()...)
	out = append(out, mediamysql.Migrations()...)
	return out
}
