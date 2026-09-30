resource "terraform_data" "example" {
  input = "fake-string"

  lifecycle {
    action_trigger {
      events  = [before_create]
      actions = [action.cloudafrica_example.example]
    }
  }
}

action "cloudafrica_example" "example" {
  config {
    configurable_attribute = "some-value"
  }
}