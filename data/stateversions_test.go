// SPDX-License-Identifier: MIT
// Copyright © 2025 Tom Straub <github.com/straubt1>

package data

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	tfe "github.com/hashicorp/go-tfe"
	"github.com/straubt1/tfx/client"
)

// newStateCreateTestServer returns a fake TFE API for a single workspace with
// a current state version at currentSerial, and records the state version
// create request body.
func newStateCreateTestServer(t *testing.T, currentSerial int64) (*client.TfxClient, *map[string]interface{}) {
	t.Helper()
	var created map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch {
		case r.URL.Path == "/api/v2/ping":
			w.Header().Set("TFP-API-Version", "2.6")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/organizations/my-org/workspaces/my-ws":
			fmt.Fprint(w, `{"data":{"id":"ws-123","type":"workspaces","attributes":{"name":"my-ws"}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/workspaces/ws-123/current-state-version":
			fmt.Fprintf(w, `{"data":{"id":"sv-current","type":"state-versions","attributes":{"serial":%d}}}`, currentSerial)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/workspaces/ws-123/actions/lock":
			fmt.Fprint(w, `{"data":{"id":"ws-123","type":"workspaces","attributes":{"name":"my-ws","locked":true}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/workspaces/ws-123/actions/unlock":
			fmt.Fprint(w, `{"data":{"id":"ws-123","type":"workspaces","attributes":{"name":"my-ws","locked":false}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/workspaces/ws-123/state-versions":
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &created); err != nil {
				t.Errorf("invalid state version create body: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"data":{"id":"sv-new","type":"state-versions","attributes":{"serial":%d}}}`, currentSerial+1)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	tfeClient, err := tfe.NewClient(&tfe.Config{Address: server.URL, Token: "test-token", HTTPClient: server.Client()})
	if err != nil {
		t.Fatalf("failed to create tfe client: %v", err)
	}
	return &client.TfxClient{Client: tfeClient, Context: context.Background(), OrganizationName: "my-org"}, &created
}

func TestCreateStateVersionFromFile(t *testing.T) {
	c, created := newStateCreateTestServer(t, 7)

	stateFile := filepath.Join(t.TempDir(), "terraform.tfstate")
	state := `{"version":4,"terraform_version":"1.9.0","serial":1,"lineage":"abc-123","outputs":{},"resources":[]}`
	if err := os.WriteFile(stateFile, []byte(state), 0o600); err != nil {
		t.Fatalf("failed to write state file: %v", err)
	}

	sv, err := CreateStateVersionFromFile(c, "my-org", "my-ws", stateFile)
	if err != nil {
		t.Fatalf("CreateStateVersionFromFile() error = %v", err)
	}
	if sv.ID != "sv-new" {
		t.Errorf("state version ID = %q, want sv-new", sv.ID)
	}

	if *created == nil {
		t.Fatal("state version was not created")
	}
	d, _ := (*created)["data"].(map[string]interface{})
	attrs, _ := d["attributes"].(map[string]interface{})

	if got := attrs["serial"]; got != float64(8) {
		t.Errorf("serial = %v, want 8", got)
	}
	if got := attrs["lineage"]; got != "abc-123" {
		t.Errorf("lineage = %v, want abc-123", got)
	}

	encoded, _ := attrs["state"].(string)
	uploaded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("state is not base64: %v", err)
	}
	var uploadedState map[string]interface{}
	if err := json.Unmarshal(uploaded, &uploadedState); err != nil {
		t.Fatalf("uploaded state is not JSON: %v", err)
	}
	if got := uploadedState["serial"]; got != float64(8) {
		t.Errorf("uploaded state serial = %v, want 8", got)
	}
	sum := md5.Sum(uploaded)
	if got := attrs["md5"]; got != hex.EncodeToString(sum[:]) {
		t.Errorf("md5 = %v, want %s", got, hex.EncodeToString(sum[:]))
	}
}

func TestCreateStateVersionFromFileMissing(t *testing.T) {
	c, created := newStateCreateTestServer(t, 7)

	_, err := CreateStateVersionFromFile(c, "my-org", "my-ws", filepath.Join(t.TempDir(), "missing.tfstate"))
	if err == nil {
		t.Fatal("expected an error for a missing state file")
	}
	if *created != nil {
		t.Error("state version should not be created for a missing file")
	}
}
