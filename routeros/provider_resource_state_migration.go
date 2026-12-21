package routeros

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func stateMigrationNameToId(resourcePath string) schema.StateUpgradeFunc {
	return func(ctx context.Context, rawState map[string]interface{}, m interface{}) (map[string]interface{}, error) {
		ColorizedMessage(ctx, INFO, fmt.Sprintf("ID attribute before migration: %#v", rawState["id"]))

		if rawState["id"] != nil {
			res, err := ReadItems(&ItemId{Name, rawState["id"].(string)}, resourcePath, m.(Client))
			if err != nil {
				return nil, err
			}

			// Resource not found.
			if len(*res) == 0 {
				rawState["id"] = ""
				ColorizedMessage(ctx, WARN, "No resource found, but the scheme has been updated.",
					map[string]interface{}{"path": resourcePath, "id": rawState["id"]})
				return rawState, nil
			}

			rawState["id"] = (*res)[0].GetID(Id)
		}

		ColorizedMessage(ctx, INFO, fmt.Sprintf("ID attribute after migration: %#v", rawState["id"]))

		return rawState, nil
	}
}

// stateMigrationNumberToString turns numbers in a state into strings, for
// attributes that changed from TypeInt to TypeString so that they also take a
// word such as "disabled". A state stored in JSON decodes a number as float64.
// Unlike an unset firewall matcher, 0 is a value here and stays "0".
func stateMigrationNumberToString(keys ...string) schema.StateUpgradeFunc {
	return func(_ context.Context, rawState map[string]interface{}, _ interface{}) (map[string]interface{}, error) {
		for _, key := range keys {
			switch v := rawState[key].(type) {
			case nil, string:
				// Absent, or already a string.
			case float64:
				rawState[key] = strconv.FormatFloat(v, 'f', -1, 64)
			default:
				rawState[key] = fmt.Sprint(v)
			}
		}
		return rawState, nil
	}
}

// stateTypeWithOldTypes is the state type of a resource whose schema had the
// given attributes with the given types, the other attributes as they are now.
// An attribute the schema no longer has is left out. Terraform uses the type
// only for a state in the flatmap format of Terraform 0.11; a JSON state is
// decoded without it.
func stateTypeWithOldTypes(s map[string]*schema.Schema, types map[string]schema.ValueType) cty.Type {
	old := make(map[string]*schema.Schema, len(s))
	for k, v := range s {
		old[k] = v
	}
	for k, t := range types {
		if _, ok := s[k]; ok {
			old[k] = &schema.Schema{Type: t, Optional: true}
		}
	}
	return (&schema.Resource{Schema: old}).CoreConfigSchema().ImpliedType()
}

func stateMigrationScalarToList(keys ...string) schema.StateUpgradeFunc {
	return func(ctx context.Context, rawState map[string]interface{}, m interface{}) (map[string]interface{}, error) {
		for _, key := range keys {
			switch value := rawState[key].(type) {
			case nil:
				// Attribute absent from the recorded state.
			case []interface{}:
				// Already migrated.
			case string:
				if value == "" {
					rawState[key] = []interface{}{}
					break
				}

				parts := strings.Split(value, ",")
				list := make([]interface{}, 0, len(parts))
				for _, part := range parts {
					// "a,,b" and "a," leave no empty element.
					if part = strings.TrimSpace(part); part != "" {
						list = append(list, part)
					}
				}
				rawState[key] = list
			case float64, bool:
				// A number (JSON state decodes it as float64) or a bool. The state stores an unset
				// Optional+Computed one as its zero value, like an unset string as "", so that is an empty
				// list too.
				if value == float64(0) || value == false {
					rawState[key] = []interface{}{}
					break
				}
				rawState[key] = []interface{}{value}
			default:
				rawState[key] = []interface{}{value}
			}
		}

		return rawState, nil
	}
}
