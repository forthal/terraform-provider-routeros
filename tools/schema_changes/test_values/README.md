# Test values

The start of the own parts (ADR-0007) of the resources that the provider has already, and how much their tests set today:

- `own/`: one file for each resource with plain functions that has no own part in `../resources/` yet (132), in the format of `../resources/`, with `needs`, `careful`, `setup` and `test`. **This is what the generator reads.**
- `data/`: what `own/` is made of.
- a tool that writes `own/`, and one that says which fields the tests with Terraform set, and with how many values.

## From here to an own part

1. Copy the four keys of `own/<resource>.yaml` into `../resources/<resource>.yaml`.
2. Delete `own/<resource>.yaml`. The converter leaves out a resource that has its own part, and its lines in `data/` count no more.

Nothing here was tried on a router: a value that one refuses is corrected in `data/`, or in the own part once there is one. After a change of `data/`:

```sh
go run ./tools/schema_changes/test_values -convert
```

`test.before` and some values name functions that the test files get with the move: `testWifiRadio`, `testRestoreRouterboardUsb` and `testRemoveUserManagerFiles`, which are closures in the tests by hand now.

## What the tests set

```sh
go run ./tools/schema_changes/test_values -capture -captured captured.json   # slow: runs every test, up to 20 minutes
go run ./tools/schema_changes/test_values -captured captured.json -format resources
```

The first command runs the acceptance tests without Terraform and without a router: it replaces `resource.Test` and the helpers that need a router by an overlay of `go test`, and writes down the configurations. The formats:

| Format | Output |
|---|---|
| `resources` | a table: common or own test, plain or own functions, the fields that are never set and those with one value |
| `fields` | every field with its number of values and examples |
| `needs` | the other resources that the test of a resource uses |
| `missing` | what `data/` still lacks: menus without two items, fields without values |

A field that a test of the client writes, without Terraform, counts as never set. "Written by the client" is an upper limit: some of these tests write values that RouterOS has to refuse.

## The data

| File | Becomes |
|---|---|
| `values-*.txt`, `none.txt` | `test.values`, `test.apart`, `test.fixed`, `test.untested` |
| `../objects.yaml` | `test.config`: the resources that `needs=` stands for |
| `items.txt`, `setup.txt` | `setup`, for the probe |
| `careful.yaml` | `careful`: fields that can restart, reset or lock out a router |
| `needs.yaml` | `needs` |
| `extra.yaml` | the exceptions of one resource, with the keys of `test` |

The rest comes from elsewhere: the values of the resources in the common life cycle test from `routeros/resource_*_lifecycle_test.go`, `test.required` from `../added/`, and `test.replaced`, the types, and what conflicts with what from the schema.

A value with `with=` goes to the test of the whole item if that has what it needs, and into a group of `test.apart` otherwise.

In the `.txt` files one line is one field or one item. `%20`, `%2C`, `%23` and `%25` stand for a space, a comma, `#` and `%`, as in `../samples.txt`.

### `values-*.txt`

```text
path argument value [value] [with=arg=value,..] [needs=menu,..] # source
```

- Write the values in this order. The last one is the one that the removal starts from, so it is never the known default of a new item: a removal that does nothing would go unnoticed. This is why some lines say `yes no`.
- One value alone is fixed: never write another one. The source says why.
- `with=` are other fields that the value needs, `!name` means that `name` has to be unset.
- `needs=` are menus that must have the items of `setup.txt`.
- There is no line for a field of a resource in the common life cycle test.

The source says how far to trust a value:

| Source | Meaning |
|---|---|
| `measured, see lists/` | a router took the value and gave it back |
| `taken by a router in the tests of the client` | the same, in `TestAccClearFields` or a test like it |
| `names of the two items in setup.txt`, `yes or no`, `text`, `a made-up secret` | follows from the type of the field, not tried |
| `measured, see samples.txt` | the probe wrote it, and a router took it |
| `from the syntax`, `chosen by hand from the syntax` or `from the documentation` | in the words and ranges, not tried |
| `fixed: ...` | why there is no second value |

### `setup.txt`

```text
menu path arg=value ...
```

The items `lifecycle-a` and `lifecycle-b` that `needs=menu` stands for, in the order to add them. RouterOS has one set of names for interfaces, VRFs and interface lists, so those that are no bridge have their kind in the name: `lifecycle-list-a`. The first word is the menu of `needs=`, the second the menu to add to: an address pool needs nothing else, a VRF needs a bridge first.

### `items.txt`

```text
path arg=value ... [needs=menu,..]
```

Two items of each menu that differ in more than their names. The probe measures a field on the one that does not have the value yet, and compares the defaults of both: a default can depend on another field. Items that could connect to something, or take over an interface, are disabled in both.

`/system/leds` has no items, as the names of the LEDs depend on the device. Neither do the menus of CRS switch chips and 60 GHz radios, which no test router has.

### `none.txt`

Fields without a value, and why.

## Checks

`go test ./tools/schema_changes/test_values` compares the data with the schema of the provider and with the measured defaults in `../added/`: every path and argument exists, the provider accepts the values, both values differ, the last one is not the default, `needs=` is in `setup.txt`, and no value is in both items already. It also makes `own/` anew and compares, and checks that `careful` allows every value, in the test and in `setup`.
