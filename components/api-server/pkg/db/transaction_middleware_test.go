package db

import (
	"net/http"
	"testing"
)

func TestBodyAllowed(t *testing.T) {
	for _, tc := range []struct {
		status int
		method string
		want   bool
	}{
		{0, http.MethodGet, true},
		{http.StatusOK, http.MethodPost, true},
		{http.StatusCreated, http.MethodPost, true},
		{http.StatusConflict, http.MethodPatch, true},
		{http.StatusNoContent, http.MethodDelete, false},
		{http.StatusNotModified, http.MethodGet, false},
		{http.StatusContinue, http.MethodPost, false},
		{http.StatusOK, http.MethodHead, false},
	} {
		if got := bodyAllowed(tc.status, tc.method); got != tc.want {
			t.Errorf("bodyAllowed(%d, %s) = %v, want %v", tc.status, tc.method, got, tc.want)
		}
	}
}
