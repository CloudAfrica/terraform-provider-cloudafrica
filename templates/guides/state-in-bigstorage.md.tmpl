---
page_title: "Store state in BigStorage"
subcategory: ""
description: |-
  Keep your Terraform or OpenTofu state in a CloudAfrica BigStorage bucket.
---

# Store state in BigStorage

Terraform and OpenTofu keep a state file that records what they manage. You can keep that file in a BigStorage bucket with the standard `s3` backend, so your team and your CI pipeline share one copy.

~> **BigStorage does not lock state.** Two runs at the same time can overwrite each other's state. Run one `apply` at a time: in CI, put every job that writes state in one concurrency group. Do not set `use_lockfile`: on a bucket with versioning on, BigStorage ignores the conditional write that it relies on, so it gives no protection.

## Set up the bucket

1. Create a bucket for state only, with versioning on, so you can go back to an earlier state. This needs a token with the `write:s3` scope. The later `ca buckets` and `ca bucket-keys` commands also need `read:s3`:

   ```shell
   ca buckets create --display-name tfstate --versioning enabled
   ```

   The platform names the bucket. `tfstate` is only its display name. The bucket shows in `ca buckets list` once it exists.

2. Create an access key that can reach only that bucket, and note its secret. This is a protected action: it needs the `protected:s3` scope, and a personal token must be paired first (see [protected actions](https://github.com/CloudAfrica/cloudafrica-cli/blob/main/docs/auth.md#protected-actions) in the `ca` documentation). `ca` asks you to confirm, or you can pass `--yes`.

   ```shell
   ca bucket-keys create --name tfstate --access-type full --bucket-resource-id BUCKET_ID
   ```

   The output has an `ACCESS KEY` and a `SECRET KEY` column. Those are the two values you export below. If you lose the secret, `ca bucket-keys reveal-secret KEY_ID` shows it again, unless you use a service-account token, which it refuses.

`BUCKET_ID` is the id that `ca buckets get NAME -q` prints. `NAME` is the bucket's name, not its display name. The backend needs that same name.

## Configure the backend

```terraform
terraform {
  backend "s3" {
    bucket = "BUCKET_NAME"
    key    = "prod/terraform.tfstate"
    region = "us-east-1"

    endpoints = {
      s3 = "https://s3.bigstorage.io"
    }

    use_path_style              = true
    skip_credentials_validation = true
    skip_region_validation      = true
    skip_requesting_account_id  = true
    skip_metadata_api_check     = true
    skip_s3_checksum            = true
  }
}
```

`region` is required by the backend but not used by BigStorage. Use one `key` for each separate configuration, such as `prod/terraform.tfstate` and `staging/terraform.tfstate`.

Pass the access key in the environment, not in the configuration:

```shell
export AWS_ACCESS_KEY_ID=ACCESS_KEY
export AWS_SECRET_ACCESS_KEY=SECRET_KEY
terraform init
```

## Keep state private

State can hold secrets, such as any value a resource marks as sensitive. Keep the bucket private, give its key to the people and pipelines that run `terraform`, and use that key for nothing else.

To go back to an earlier state, download an older version of the state object from the bucket and push it with `terraform state push -force`. The `-force` is needed because the older state has a lower serial number.
