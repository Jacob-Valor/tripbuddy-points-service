package adminapi_test

import (
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/contract"
)

func TestRoutesMatchContract(t *testing.T) {
	served, documented, err := contract.Diff(newRouter(&fake{}), "../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(served) > 0 || len(documented) > 0 {
		t.Errorf("served but not in contracts/http/admin.openapi.json: %v\nin the contract but not served: %v", served, documented)
	}
}
