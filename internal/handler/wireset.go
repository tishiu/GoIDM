package handler

import (
	consumers "GOIDM/internal/handler/consumer"
	"GOIDM/internal/handler/grpc"
	"GOIDM/internal/handler/http"
	"GOIDM/internal/handler/jobs"

	"github.com/google/wire"
)

var WireSet = wire.NewSet(
	grpc.WireSet,
	http.WireSet,
	consumers.WireSet,
	jobs.WireSet,
)
