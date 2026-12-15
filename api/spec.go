// Package api holds the OpenAPI document of the REST API (FR-1001).
package api

import _ "embed"

// OpenAPI is api/openapi.yaml, served at GET /api/v1/openapi.yaml.
//
//go:embed openapi.yaml
var OpenAPI []byte
