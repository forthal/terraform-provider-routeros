package routeros

import (
	"context"
	"fmt"
	"strings"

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
