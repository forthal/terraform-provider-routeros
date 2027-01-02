# Secrets outside the state

Terraform saves each value of a configuration in its state, also a password, and a saved plan has it, too. `sensitive` only hides it on the screen. A **write-only** attribute is saved in neither. This provider has one for a secret as a pair, next to the attribute that you know:

| Attribute | In the state | What it does |
|---|---|---|
| `password` | yes | as before |
| `password_wo` | **no** | the secret, sent to the router as `password` |
| `password_wo_version` | yes | a number of your choice: another number sends `password_wo` again |

So far `routeros_ppp_secret` has them. The other secrets follow.

Write-only attributes need Terraform 1.11 or OpenTofu 1.11, or newer. With an older one a configuration with `password_wo` is an error, and everything else works as before.

## Example

```terraform
variable "ppp_password" {
  type      = string
  sensitive = true
  ephemeral = true # Otherwise a saved plan has the value of the variable.
}

resource "routeros_ppp_secret" "user" {
  name                = "user"
  password_wo         = var.ppp_password
  password_wo_version = 1
}
```

The value can also come from an `ephemeral` resource of another provider, such as one that reads it from a vault. Do not take it from a normal resource or data source, such as `random_password`: that one has it in the state. An apply of a saved plan needs the value of an ephemeral variable again.

## Change a secret

Change the secret **and** the number:

```terraform
password_wo         = var.ppp_password # another value
password_wo_version = 2                # was 1
```

The plan shows only the number, and the apply sends the secret. **Without another number nothing is sent, and no plan says so:** Terraform has no old secret to compare with. A change of something else, such as `comment`, does not send it either. A new item always gets it, also one that replaces another.

If the apply fails, nobody knows which secret the router has: it can have taken the new one before the connection broke. The state then has the number `0`, and the next apply sends what the configuration has, whichever number that is.

An error of RouterOS can repeat the value it refuses. The provider puts `(sensitive)` in its place, but **not for a secret of up to three characters**: it would be part of too many words.

### With `ignore_changes`

With `password_wo_version` in `ignore_changes` a new number sends nothing, and the plan does not show it. That also holds after an apply that failed, when the state has the number `0`. And the first number cannot be ignored: a plan that adds `password_wo` to an item that exists, or that an `import` block brings in, is an error then. Take `password_wo_version` out of `ignore_changes` for that apply.

`password_wo` itself needs no `ignore_changes`, as no plan compares it. **With both in `ignore_changes`, `password_wo` is never sent to an item that exists**, and no plan says so.

If you replace `password` at the same time, the plan shows `password` with `-> null` and **no new number**. That means: the old secret goes, and nothing takes its place. The apply stops with an error before it sends anything. Take both out of `ignore_changes`.

## What the plan does not see

**A secret that somebody has changed on the router** shows no change. The provider does not compare it, and keeps what the router reports out of the state. To set yours again, change the number.

## Move from `password`

Replace the line by the two new ones:

```terraform
# password          = "..."
password_wo         = var.ppp_password
password_wo_version = 1
```

The plan shows `password` with `-> null` **and the new number**. With the number the secret is not cleared: the apply sends the one of `password_wo`, and nothing else changes on the router. Without it, see [With `ignore_changes`](#with-ignore_changes). From then on the state has no secret.

What the provider itself makes of a secret, and has in another attribute, is empty from then on, too.

**Older versions of the state still have it**, as `terraform.tfstate.backup` and in the history of a remote backend, and so has the saved plan of this step. Set a new secret when you move, or delete them.

To go back, write `password` in place of the two lines.

## After an import

The state of an import has the secret of the router, if the login of Terraform may read it (policy `sensitive`). The first apply with `password_wo` sends yours and takes the other one out of the state, as above.

With an `import` block a saved plan (`terraform plan -out`) has it, too: delete the file after the apply.

To keep it out of the state from the beginning, import with a login without the policy `sensitive`: RouterOS then does not tell the secret.

## Remove a secret

Remove both lines. That does the same as removing the line of `password` ([Removing a line](removing_a_line.md)): for `routeros_ppp_secret` the apply clears the password. The plan shows only the number with `-> null`, so a warning says what goes.

An empty `password_wo` is an error: most often something is missing where the secret comes from.

## After an update of the provider

Terraform saves in the state which attributes are secret, and only a refresh brings that up to date. So the first plan with `-refresh=false` after the update can show an update in place without a change. Plan once without the option, and it is gone. An apply of it does not change the router either.
