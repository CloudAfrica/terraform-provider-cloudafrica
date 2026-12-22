---
page_title: "Troubleshooting"
subcategory: ""
description: |-
  What the provider's errors mean and what to do about them.
---

# Troubleshooting

When you contact CloudAfrica support about an error, include its `Request ID` line.

## this action needs a paired token

A personal token needs a paired secret for protected actions, such as deleting a VM, a VPC or a VIP, or changing the members or public IP of a VIP. Pair it as described in the Authenticate section of the provider documentation, then run Terraform again. If you set `elevation` and the error says the window may have ended, pair the token again with the same secret. A service-account token needs no pairing, but it cannot create or delete a VPC.

## token lacks a required scope

The token does not have a scope the action needs. Create a token with the missing scope in the customer portal. The Token scopes section of the provider documentation lists what each action needs.

## the public API is not enabled for this account

Contact CloudAfrica support to enable API access.

## account limit reached

The error gives the limit and how much of it you use. Free up the resource, or contact CloudAfrica support.

## resource not ready

The provider tried several times and gave up because the resource was still changing. Apply again later.

## Cannot change ... after creation

The attribute is fixed when the resource is created. Either set it back to the value in state, or rebuild the resource. See "Changes that need a rebuild" in the guide "How the provider treats a VM".

## Creating VM: could not confirm that the operation finished

The provider lost track of the create, for example because the timeout ran out. Read the rest of the message: it says whether the VM is recorded in state as tainted, or whether you must look for it in the customer portal first. See "A create that does not finish" in the same guide. To allow more time, set `timeouts` on the VM. The create timeout is 60 minutes by default.

## Creating, attaching or adding: could not confirm the result

The provider could not confirm that the create took effect, for example because it got no answer or a server error. The new resource is not in state, and the provider does not know its id. Applying again may create a second one, so do not apply again yet. Look for the VM or the VPC in the customer portal. For the other resources, the message says what to look for. Once it appears, import it: a firewall rule with `<vm_id>/<rule_id>`, a placement group with its id, a VIP or its public IP with `<vpc_id>/<vip_id>`, a VIP member with `<vm_id>/<vip_id>`, and a VIP firewall rule with `<vpc_id>/<vip_id>/<rule_id>`.

## Renaming VM, Deleting VPC and other changes: could not confirm the result

The provider could not confirm that a change to an existing resource took effect, for example because it got no answer. Do not assume it failed. Run `terraform plan`: the plan reads what the platform reports and shows what is left to do.

## A data source or a VPC fails with a service-account token

A service-account token cannot read SSH keys, so `cloudafrica_ssh_key` and `cloudafrica_ssh_keys` fail. Put the key ids in `ssh_key_ids` as literal values. It cannot create or delete a VPC either: read one with the `cloudafrica_vpc` data source. See "Unattended use (CI)" in the provider documentation.
