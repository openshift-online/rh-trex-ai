package grpcutil

import (
	"log/slog"
	"net/http"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pb "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/grpc/rh_trex/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ServiceErrorToGRPC converts a ServiceError to a gRPC status error. A server
// error (HTTP 5xx) is logged in full and sent with only its public reason, so
// internal detail such as database error text never reaches the caller.
func ServiceErrorToGRPC(svcErr *errors.ServiceError) error {
	code := HTTPStatusToGRPCCode(svcErr.HttpCode)
	if svcErr.HttpCode >= http.StatusInternalServerError {
		slog.Error("gRPC request failed", "error", svcErr)
	}
	return status.Error(code, svcErr.PublicReason())
}

func HTTPStatusToGRPCCode(httpCode int) codes.Code {
	switch httpCode {
	case http.StatusBadRequest:
		return codes.InvalidArgument
	case http.StatusUnauthorized:
		return codes.Unauthenticated
	case http.StatusForbidden:
		return codes.PermissionDenied
	case http.StatusNotFound:
		return codes.NotFound
	case http.StatusConflict:
		return codes.AlreadyExists
	case http.StatusUnprocessableEntity:
		return codes.InvalidArgument
	case http.StatusTooManyRequests:
		return codes.ResourceExhausted
	case http.StatusServiceUnavailable:
		return codes.Unavailable
	case http.StatusGatewayTimeout:
		return codes.DeadlineExceeded
	default:
		if httpCode >= 400 && httpCode < 500 {
			return codes.InvalidArgument
		}
		return codes.Internal
	}
}

func APIEventTypeToProto(et api.EventType) pb.EventType {
	switch et {
	case api.CreateEventType:
		return pb.EventType_EVENT_TYPE_CREATED
	case api.UpdateEventType:
		return pb.EventType_EVENT_TYPE_UPDATED
	case api.DeleteEventType:
		return pb.EventType_EVENT_TYPE_DELETED
	default:
		return pb.EventType_EVENT_TYPE_UNSPECIFIED
	}
}
