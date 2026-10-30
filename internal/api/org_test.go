package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListMyOrganizations_DecodesResultArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/organizations", r.URL.Path)
		_, _ = w.Write([]byte(`{"result":[{"name":"acme","description":"설명","createdAt":"2026-10-30","projectCount":3,"role":"admin"}]}`))
	}))
	defer server.Close()

	orgs, err := NewClient(server.URL, "t").ListMyOrganizations(context.Background())

	require.NoError(t, err)
	require.Len(t, orgs, 1)
	assert.Equal(t, "acme", orgs[0].Name)
	assert.Equal(t, "admin", orgs[0].Role)
	assert.Equal(t, 3, orgs[0].ProjectCount)
}

func TestGetOrganization_UnwrapsResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/orgs/acme", r.URL.Path)
		_, _ = w.Write([]byte(`{"result":{"name":"acme","description":null,"projectCount":0}}`))
	}))
	defer server.Close()

	org, err := NewClient(server.URL, "t").GetOrganization(context.Background(), "acme")

	require.NoError(t, err)
	assert.Equal(t, "acme", org.Name)
	assert.Equal(t, "", org.Description)
	assert.Equal(t, "", org.Role)
}
