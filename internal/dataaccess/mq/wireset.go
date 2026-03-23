package mq

import (
	"GOIDM/internal/dataaccess/mq/consumer"
	"GOIDM/internal/dataaccess/mq/producer"
	"github.com/google/wire"
)

var WireSet = wire.NewSet(
	consumer.WireSet,
	producer.WireSet,
)
