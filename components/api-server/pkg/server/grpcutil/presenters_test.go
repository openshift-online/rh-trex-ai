package grpcutil

import (
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

func TestServiceErrorToGRPCHidesServerErrorDetail(t *testing.T) {
	RegisterTestingT(t)
	st, ok := status.FromError(ServiceErrorToGRPC(errors.GeneralError("Unable to list resources: %s", "pq: secret")))
	Expect(ok).To(BeTrue())
	Expect(st.Code()).To(Equal(codes.Internal))
	Expect(st.Message()).To(Equal("Unspecified error"))
}

func TestServiceErrorToGRPCKeepsClientErrorReason(t *testing.T) {
	RegisterTestingT(t)
	st, ok := status.FromError(ServiceErrorToGRPC(errors.BadRequest("species is not a sortable field")))
	Expect(ok).To(BeTrue())
	Expect(st.Code()).To(Equal(codes.InvalidArgument))
	Expect(st.Message()).To(Equal("species is not a sortable field"))
}
