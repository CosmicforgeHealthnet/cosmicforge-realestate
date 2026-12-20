package integration

import (
	"bytes"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"io"
	"net/http"
)

func (c *commercialHarness) supplySigner(service platform.Service) *serviceauth.Signer {
	c.t.Helper()
	key := testkit.SigningKey(c.t, "disposable-supply-"+string(service))
	if e := c.registry.Add(service, key.KID, key.PublicKey()); e != nil {
		c.t.Fatal(e)
	}
	signer, e := serviceauth.NewSigner(serviceauth.SignerConfig{Service: service, Key: key})
	if e != nil {
		c.t.Fatal(e)
	}
	return signer
}

func (c *commercialHarness) rootCall(path string, body any, headers map[string]string) (int, []byte) {
	c.t.Helper()
	raw, _ := json.Marshal(body)
	request, e := http.NewRequest("POST", c.server.URL+path, bytes.NewReader(raw))
	if e != nil {
		c.t.Fatal(e)
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, e := http.DefaultClient.Do(request)
	if e != nil {
		c.t.Fatal(e)
	}
	defer response.Body.Close()
	result, e := io.ReadAll(response.Body)
	if e != nil {
		c.t.Fatal(e)
	}
	return response.StatusCode, result
}
