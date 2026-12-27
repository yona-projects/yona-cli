package api

import (
	"context"
	"io"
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

func TestCreateOrganization_OmitsEmptyDescription(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/orgs", r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		assert.JSONEq(t, `{"name":"acme"}`, string(body))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"name":"acme","description":null,"projectCount":0,"role":"admin"}}`))
	}))
	defer server.Close()

	org, err := NewClient(server.URL, "t").CreateOrganization(context.Background(), CreateOrganizationRequest{Name: "acme"})

	require.NoError(t, err)
	assert.Equal(t, "acme", org.Name)
	assert.Equal(t, "admin", org.Role)
}

func TestUpdateOrganization_SendsOnlyGivenFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/orgs/acme", r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		assert.JSONEq(t, `{"name":"acme2"}`, string(body))
		_, _ = w.Write([]byte(`{"result":{"name":"acme2","description":"설명","projectCount":1,"role":"admin"}}`))
	}))
	defer server.Close()

	name := "acme2"
	org, err := NewClient(server.URL, "t").UpdateOrganization(context.Background(), "acme", UpdateOrganizationRequest{Name: &name})

	require.NoError(t, err)
	assert.Equal(t, "acme2", org.Name)
}
