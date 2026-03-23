//go:build wireinject
// +build wireinject

//
//go:generate go run github.com/google/wire/cmd/wire
package wiring

import (
	"github.com/google/wire"

	"GOIDM/internal/app"
	"GOIDM/internal/configs"
	"GOIDM/internal/dataaccess"
	"GOIDM/internal/handler"
	"GOIDM/internal/logic"
	"GOIDM/internal/utils"
)

var WireSet = wire.NewSet(
	configs.WireSet,
	utils.WireSet,
	dataaccess.WireSet,
	logic.WireSet,
	handler.WireSet,
	app.WireSet,
)

func InitializeStandaloneServer(configFilePath configs.ConfigFilePath) (*app.StandaloneServer, func(), error) {
	wire.Build(WireSet)
	return nil, nil, nil
}
