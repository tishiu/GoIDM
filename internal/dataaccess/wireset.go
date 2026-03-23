package dataaccess

import (
	"GOIDM/internal/dataaccess/cache"
	"GOIDM/internal/dataaccess/database"
	"GOIDM/internal/dataaccess/file"
	"GOIDM/internal/dataaccess/mq"

	"github.com/google/wire"
)

var WireSet = wire.NewSet(
	cache.WireSet,
	database.WireSet,
	mq.WireSet,
	file.WireSet,
)
