package provider

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var protoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"cloudafrica": providerserver.NewProtocol6WithError(New("test")()),
}

// accEnv is where an acceptance test runs: an in-memory fake API unless
// CLOUDAFRICA_ENDPOINT is set, in which case that real endpoint with
// CLOUDAFRICA_TOKEN. fake is nil against a real endpoint. Acceptance tests
// never run against production: see checkAccEndpoint.
type accEnv struct {
	endpoint string
	token    string
	fake     *fakeapi.Server
}

func newAccEnv(t testing.TB) accEnv {
	t.Helper()
	env, err := resolveAccEnv(t)
	if err != nil {
		t.Fatal(err)
	}
	// A config that forgets the provider block must not reach the default endpoint.
	t.Setenv(envEndpoint, env.endpoint)
	return env
}

// resolveAccEnv picks the environment and refuses one tests must not run against.
func resolveAccEnv(t testing.TB) (accEnv, error) {
	t.Helper()
	var env accEnv
	if endpoint := os.Getenv(envEndpoint); endpoint != "" {
		env = accEnv{endpoint: endpoint, token: os.Getenv(envToken)}
	} else {
		fake := fakeapi.New()
		srv := httptest.NewServer(fake)
		t.Cleanup(srv.Close)
		env = accEnv{endpoint: srv.URL, token: "cak_test", fake: fake}
		// The fake decides about pairing: the caller's own secret stays out.
		t.Setenv(envElevation, "")
	}
	return env, checkAccEndpoint(env.endpoint)
}

func TestNewAccEnvPinsTheEndpoint(t *testing.T) {
	t.Setenv(envEndpoint, "")
	env := newAccEnv(t)
	if got := os.Getenv(envEndpoint); env.endpoint == "" || got != env.endpoint {
		t.Errorf("%s = %q, want %q", envEndpoint, got, env.endpoint)
	}
}

// fatalRecorder records a Fatal instead of failing the test that owns it.
type fatalRecorder struct {
	testing.TB
	failed bool
}

func (r *fatalRecorder) Fatal(...any) {
	r.failed = true
	runtime.Goexit()
}

func TestNewAccEnvRefusesProduction(t *testing.T) {
	t.Setenv(envEndpoint, defaultEndpoint)
	r := &fatalRecorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		newAccEnv(r)
	}()
	<-done
	if !r.failed {
		t.Error("production accepted")
	}
}

// checkAccEndpoint refuses a URL that acceptance tests must not be pointed at:
// an empty one (the provider would use its default) and production.
func checkAccEndpoint(endpoint string) error {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("acceptance endpoint %q is not a URL with a host", endpoint)
	}
	prod, err := url.Parse(defaultEndpoint)
	if err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), prod.Hostname()) {
		return fmt.Errorf("acceptance tests create and destroy resources: refusing the production endpoint %q", endpoint)
	}
	return nil
}

func TestCheckAccEndpoint(t *testing.T) {
	for _, bad := range []string{
		"", "   ", "api.cloudafrica.net", defaultEndpoint, "https://api.cloudafrica.net/",
		"HTTPS://API.CloudAfrica.NET:443", "http://api.cloudafrica.net.",
	} {
		if checkAccEndpoint(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"https://staging-api.example.test", "http://127.0.0.1:1234"} {
		if err := checkAccEndpoint(good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}

// requireFake skips a test that needs the fake API's hooks.
func (e accEnv) requireFake(t *testing.T) {
	t.Helper()
	if e.fake == nil {
		t.Skip("needs the in-memory fake API; unset " + envEndpoint)
	}
}

func (e accEnv) config(body string) string {
	return fmt.Sprintf("provider \"cloudafrica\" {\n  endpoint = %q\n  token    = %q\n}\n\n%s", e.endpoint, e.token, body)
}

func (e accEnv) client(t *testing.T) *cloudafrica.Client {
	t.Helper()
	c, err := cloudafrica.New(e.endpoint, cloudafrica.StaticToken(e.token))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func randomName() string { return acctest.RandomWithPrefix("tfacc") }

// createVPCOutOfBand creates a VPC behind Terraform's back and returns its id.
func (e accEnv) createVPCOutOfBand(t *testing.T, name, description string) string {
	t.Helper()
	body := cloudafrica.PublicVpcCreateRequest{Name: name, Description: &description}
	res, err := e.client(t).API.CreateVpcWithResponse(context.Background(), nil, body)
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil || res.JSON201 == nil || res.JSON201.Id == nil {
		t.Fatalf("creating VPC out of band: %v", err)
	}
	return *res.JSON201.Id
}

// testCheckListContainsVPC checks that some element of a vpcs list is named name.
func testCheckListContainsVPC(addr, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not in state", addr)
		}
		for k, v := range rs.Primary.Attributes {
			if strings.HasPrefix(k, "vpcs.") && strings.HasSuffix(k, ".name") && v == name {
				return nil
			}
		}
		return fmt.Errorf("no VPC named %q in %s", name, addr)
	}
}
