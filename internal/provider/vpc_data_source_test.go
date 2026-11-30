package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const vpcDataBase = `
resource "cloudafrica_vpc" "test" {
  name        = %q
  description = "for lookup"
}
`

func TestAccVPCDataSource_byIDAndByName(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: env.config(fmt.Sprintf(vpcDataBase, name) + `
data "cloudafrica_vpc" "by_id" {
  id = cloudafrica_vpc.test.id
}
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.cloudafrica_vpc.by_id", "id", vpcAddr, "id"),
					resource.TestCheckResourceAttr("data.cloudafrica_vpc.by_id", "name", name),
					resource.TestCheckResourceAttr("data.cloudafrica_vpc.by_id", "description", "for lookup"),
					resource.TestCheckResourceAttrPair("data.cloudafrica_vpc.by_id", "created_at", vpcAddr, "created_at"),
					resource.TestCheckResourceAttrPair("data.cloudafrica_vpc.by_id", "dns_servers.#", vpcAddr, "dns_servers.#"),
				),
			},
			{
				Config: env.config(fmt.Sprintf(vpcDataBase, name) + fmt.Sprintf(`
data "cloudafrica_vpc" "by_name" {
  name = %q
}
`, name)),
				Check: resource.TestCheckResourceAttrPair("data.cloudafrica_vpc.by_name", "id", vpcAddr, "id"),
			},
		},
	})
}

func TestAccVPCDataSource_nameNotFound(t *testing.T) {
	env := newAccEnv(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(`
data "cloudafrica_vpc" "missing" {
  name = "tfacc-does-not-exist"
}
`),
			ExpectError: regexp.MustCompile(`No VPC named "tfacc-does-not-exist"`),
		}},
	})
}

func TestAccVPCDataSource_duplicateNameAsksForID(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(fmt.Sprintf(`
resource "cloudafrica_vpc" "a" {
  name = %[1]q
}

resource "cloudafrica_vpc" "b" {
  name = %[1]q
}

data "cloudafrica_vpc" "dup" {
  name       = %[1]q
  depends_on = [cloudafrica_vpc.a, cloudafrica_vpc.b]
}
`, name)),
			ExpectError: regexp.MustCompile(`More than one VPC named`),
		}},
	})
}

func TestAccVPCDataSource_requiresExactlyOneOfIDAndName(t *testing.T) {
	env := newAccEnv(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      env.config("data \"cloudafrica_vpc\" \"none\" {}\n"),
				ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration`),
			},
			{
				Config:      env.config("data \"cloudafrica_vpc\" \"both\" {\n  id   = \"vpc-1\"\n  name = \"x\"\n}\n"),
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
		},
	})
}

func TestAccVPCsDataSource_listsAll(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(fmt.Sprintf(vpcDataBase, name) + `
data "cloudafrica_vpcs" "all" {
  depends_on = [cloudafrica_vpc.test]
}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr("data.cloudafrica_vpcs.all", "vpcs.#", regexp.MustCompile(`^[1-9]`)),
				testCheckListContainsVPC("data.cloudafrica_vpcs.all", name),
			),
		}},
	})
}

func TestAccVPCDataSources_readPastTheFirstPage(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.SetMaxPageSize(1)
	env.createVPCOutOfBand(t, "tfacc-first", "")
	second := env.createVPCOutOfBand(t, "tfacc-second", "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(`
data "cloudafrica_vpc" "second" {
  name = "tfacc-second"
}

data "cloudafrica_vpcs" "all" {}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.cloudafrica_vpc.second", "id", second),
				resource.TestCheckResourceAttr("data.cloudafrica_vpcs.all", "vpcs.#", "2"),
			),
		}},
	})
}
