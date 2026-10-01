package provider

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/client"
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
// CLOUDAFRICA_TOKEN. fake is nil against a real endpoint.
type accEnv struct {
	endpoint string
	token    string
	fake     *fakeapi.Server
}

func newAccEnv(t *testing.T) accEnv {
	t.Helper()
	if endpoint := os.Getenv(envEndpoint); endpoint != "" {
		return accEnv{endpoint: endpoint, token: os.Getenv(envToken)}
	}
	fake := fakeapi.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return accEnv{endpoint: srv.URL, token: "cak_test", fake: fake}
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

func (e accEnv) client(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(e.endpoint, e.token)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func randomName() string { return acctest.RandomWithPrefix("tfacc") }

// createVPCOutOfBand creates a VPC behind Terraform's back and returns its id.
func (e accEnv) createVPCOutOfBand(t *testing.T, name, description string) string {
	t.Helper()
	body := client.PublicVpcCreateRequest{Name: name, Description: &description}
	res, err := e.client(t).API.PublicVpcsResourceCreateWithResponse(context.Background(), nil, body)
	if err == nil {
		err = client.CheckResponse(res.HTTPResponse, res.Body)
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
