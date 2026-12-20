package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"io"
	"net/http"
)

func opsRec(c *commercialHarness, u *businessUser, method, path string, body any, status int) businesshttp.OpsRecord {
	c.t.Helper()
	return commercialData[businesshttp.OpsRecord](c.t, c.must(u, method, path, body, status))
}

func opsMove(c *commercialHarness, u *businessUser, path string, rec businesshttp.OpsRecord, cmd businesshttp.OpsRecordTransition, status int) businesshttp.OpsRecord {
	c.t.Helper()
	cmd.Version = rec.Version
	if cmd.Reason == "" {
		cmd.Reason = "Governed operational transition"
	}
	if status != 200 {
		c.must(u, "POST", path+"/"+rec.ID.String()+"/transitions", cmd, status)
		return rec
	}
	return opsRec(c, u, "POST", path+"/"+rec.ID.String()+"/transitions", cmd, 200)
}

func (c *commercialHarness) rootGet(path string, headers map[string]string) (int, []byte) {
	c.t.Helper()
	request, e := http.NewRequest("GET", c.server.URL+path, nil)
	if e != nil {
		c.t.Fatal(e)
	}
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
