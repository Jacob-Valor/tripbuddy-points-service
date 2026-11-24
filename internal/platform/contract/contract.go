// Package contract compares a chi router with the OpenAPI file that documents it, so a route
// cannot be added, removed or renamed without its contract (contracts/README.md). Tests only.
package contract

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Diff lists routes served but not in the OpenAPI file and the other way round, as "METHOD /path".
func Diff(h http.Handler, openapiPath string) (served, documented []string, err error) {
	routes, ok := h.(chi.Routes)
	if !ok {
		return nil, nil, fmt.Errorf("handler %T is not a chi router", h)
	}
	have := map[string]bool{}
	err = chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		have[method+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(openapiPath) //nolint:gosec // tests pass a repo path
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, nil, err
	}
	want := map[string]bool{}
	for path, ops := range doc.Paths {
		for method := range ops {
			want[strings.ToUpper(method)+" "+path] = true
		}
	}
	for k := range have {
		if !want[k] {
			served = append(served, k)
		}
	}
	for k := range want {
		if !have[k] {
			documented = append(documented, k)
		}
	}
	slices.Sort(served)
	slices.Sort(documented)
	return served, documented, nil
}
