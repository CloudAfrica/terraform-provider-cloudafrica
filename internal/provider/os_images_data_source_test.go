// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccOSImagesDataSource_lists(t *testing.T) {
	env := newAccEnv(t)
	const all = "data.cloudafrica_os_images.all"
	check := resource.TestMatchResourceAttr(all, "os_images.#", regexp.MustCompile(`^[1-9]`))
	if env.fake != nil {
		// More images than one page holds.
		env.fake.SetMaxPageSize(1)
		check = resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(all, "os_images.#", "2"),
			resource.TestCheckResourceAttr(all, "os_images.0.id", "img-1"),
			resource.TestCheckResourceAttr(all, "os_images.0.name", "Ubuntu 24.04"),
			resource.TestCheckResourceAttr(all, "os_images.0.os", "ubuntu"),
			resource.TestCheckResourceAttr(all, "os_images.0.version", "24.04"),
			resource.TestCheckResourceAttr(all, "os_images.0.description", "Ubuntu LTS"),
			resource.TestCheckResourceAttr(all, "os_images.0.min_vcpus", "1"),
			resource.TestCheckResourceAttr(all, "os_images.0.min_ram_mib", "2048"),
			resource.TestCheckResourceAttr(all, "os_images.0.min_disk_gib", "20"),
			resource.TestCheckResourceAttr(all, "os_images.0.requires_ssh_key", "true"),
			resource.TestCheckResourceAttr(all, "os_images.1.id", "img-2"),
			resource.TestCheckNoResourceAttr(all, "os_images.1.os"),
			resource.TestCheckNoResourceAttr(all, "os_images.1.min_vcpus"),
		)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config("data \"cloudafrica_os_images\" \"all\" {}\n"),
			Check:  check,
		}},
	})
}
