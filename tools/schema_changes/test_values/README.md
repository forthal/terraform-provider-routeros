# Test values

Two things about the resources that the provider has:

- a tool that says which fields the tests with Terraform set, and with how many values;
- `data/`: values for the fields that have none or one, for the generated life cycle tests and for the probe.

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

One line is one field or one item. `%20`, `%2C`, `%23` and `%25` stand for a space, a comma, `#` and `%`, as in `../samples.txt`.

### `values-*.txt`

```text
path argument value [value] [with=arg=value,..] [needs=menu,..] # source
```

- Write the values in this order. The last one is the one that the removal starts from, so it is never the known default of a new item: a removal that does nothing would go unnoticed. This is why some lines say `yes no`.
- One value alone is fixed: never write another one. The source says why.
- `with=` are other fields that the value needs, `!name` means that `name` has to be unset.
- `needs=` are menus that must have the items of `setup.txt`.
- There is no line for a field with values in `../samples.txt`, or of a resource in the common life cycle test.

The source says how far to trust a value:

| Source | Meaning |
|---|---|
| `measured, see lists/` | a router took the value and gave it back |
| `taken by a router in the tests of the client` | the same, in `TestAccClearFields` or a test like it |
| `names of the two items in setup.txt`, `yes or no`, `text`, `a made-up secret` | follows from the type of the field, not tried |
| `from the syntax`, `chosen by hand from the syntax` | in the words and ranges of the syntax, not tried |
| `fixed: ...` | why there is no second value |

### `setup.txt`

```text
menu path arg=value ...
```

The items `lifecycle-a` and `lifecycle-b` that `needs=menu` stands for, in the order to add them. The first word is the menu of `needs=`, the second the menu to add to: an address pool needs nothing else, a VRF needs a bridge first.

### `items.txt`

```text
path arg=value ... [needs=menu,..]
```

Two items of each menu that differ in more than their names. The probe measures a field on the one that does not have the value yet, and compares the defaults of both: a default can depend on another field. Items that could connect to something, or take over an interface, are disabled in both.

`/system/leds` has no items, as the names of the LEDs depend on the device. Neither have the menus of CRS switch chips and 60 GHz radios, which no test router has.

### `none.txt`

Fields without a value, and why.

## Checks

`go test ./tools/schema_changes/test_values` compares the data with the schema of the provider and with the measured defaults in `../added/`: every path and argument exists, the provider accepts the values, both values differ, the last one is not the default, `needs=` is in `setup.txt`, and no value is in both items already.
