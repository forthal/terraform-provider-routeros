package routeros

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var (
	// A menu path: '/ip/firewall/address-list'. Menu names are lower case,
	// with digits and hyphens ('/interface/6to4', '/ip/dhcp-server/lease').
	apiCommandPathRe = regexp.MustCompile(`^(/[a-z0-9][a-z0-9-]*)+$`)
	// An argument name of print: 'count-only', 'detail', '.proplist'.
	apiCommandArgRe = regexp.MustCompile(`^(\.proplist|[a-z][a-z0-9-]*)$`)
	// Arguments of print that write to the router ('file', 'append') or
	// never finish ('follow', 'follow-only', 'interval').
	apiCommandDeniedArgs = map[string]string{
		"append":      "writes the output to a file on the router",
		"file":        "writes the output to a file on the router",
		"follow":      "never finishes",
		"follow-only": "never finishes",
		"interval":    "never finishes",
	}
)

// DatasourceApiCommand runs print on any menu and returns the rows it
// answers with, for menus and queries that have no data source of their own.
// Only print is ever sent: the path is a menu, the command is always appended
// by the provider, and arguments that make print write to the router or run
// forever are rejected.
func DatasourceApiCommand() *schema.Resource {
	return &schema.Resource{
		ReadContext: datasourceApiCommandRead,
		Description: "Runs `print` on any RouterOS menu and returns the rows it answers with, over REST and over " +
			"the API alike. Use it for menus and queries that have no data source of their own, for example " +
			"counting the entries of a firewall address list. It only reads the router: the provider always " +
			"sends `print`, and refuses arguments that make `print` write a file or never finish. The result is " +
			"stored in the Terraform state like any data source: printing menus that hold secrets (`/ppp/secret`, " +
			"`/interface/wireguard`) puts them in the state. The `TF_LOG` output at `DEBUG` has the answers, too, with " +
			"the values of the fields known to hold a secret hidden.",
		Schema: map[string]*schema.Schema{
			"path": {
				Type:     schema.TypeString,
				Required: true,
				Description: "Menu to print, for example `/ip/firewall/address-list`. A trailing `/print` is " +
					"accepted and dropped. Other commands (`add`, `set`, `remove`, ...) cannot be run: the path " +
					"must be a menu, and `print` is appended to it.",
				ValidateDiagFunc: func(v interface{}, p cty.Path) diag.Diagnostics {
					if _, err := apiCommandPath(v.(string)); err != nil {
						return diag.FromErr(err)
					}
					return nil
				},
			},
			"words": {
				Type:     schema.TypeList,
				Optional: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
					ValidateDiagFunc: func(v interface{}, p cty.Path) diag.Diagnostics {
						if _, _, err := apiCommandWords([]interface{}{v}); err != nil {
							return diag.FromErr(err)
						}
						return nil
					},
				},
				Description: "Arguments of `print` and query words, in the form of the RouterOS API. A word " +
					"starting with `?` is a query word (`?list=blocklist`, `?disabled=false`, `?#|`); it selects " +
					"rows as `where` does in the console. Any other word is an argument of `print`, `name` or " +
					"`name=value` (a leading `=` as in the API is accepted): `count-only`, `detail`, " +
					"`.proplist=name,address`. The arguments `file`, `append`, `follow`, `follow-only` and " +
					"`interval` are refused.",
			},
			"result": {
				Type:      schema.TypeList,
				Computed:  true,
				Sensitive: true,
				Description: "The rows of the answer, each a map from the RouterOS property name to its value as " +
					"a string. A `print` that answers with one value instead of rows (`count-only`) gives one row " +
					"with the key `ret`. Terraform hides the result, as it may hold secrets. Use " +
					"`nonsensitive(data.routeros_api_command.example.result)` to show it in an output or to use it in " +
					"`for_each`, for a menu without secrets.",
				Elem: &schema.Schema{
					Type: schema.TypeMap,
					Elem: &schema.Schema{Type: schema.TypeString},
				},
			},
		},
	}
}

// apiCommandPath checks the menu path and drops a trailing '/print'.
func apiCommandPath(path string) (string, error) {
	p := strings.TrimSuffix(strings.TrimSuffix(path, "/"), "/print")
	if !apiCommandPathRe.MatchString(p) || strings.HasSuffix(p, "/print") {
		return "", fmt.Errorf("path %q is not a RouterOS menu: expected lower-case names separated by '/', "+
			"like /ip/firewall/address-list", path)
	}
	return p, nil
}

// apiCommandWords splits the words into query words (without their '?') and
// arguments of print.
func apiCommandWords(words []interface{}) ([]string, MikrotikItem, error) {
	var query []string
	args := MikrotikItem{}

	for _, w := range words {
		word, _ := w.(string)

		if q, ok := strings.CutPrefix(word, "?"); ok {
			if q == "" {
				return nil, nil, fmt.Errorf("query word %q is empty", word)
			}
			query = append(query, q)
			continue
		}

		name, value, _ := strings.Cut(strings.TrimPrefix(word, "="), "=")
		if !apiCommandArgRe.MatchString(name) {
			return nil, nil, fmt.Errorf("word %q is neither a query word (?name=value) nor an argument of print "+
				"(name or name=value)", word)
		}
		if why, ok := apiCommandDeniedArgs[name]; ok {
			return nil, nil, fmt.Errorf("argument %q of print is not allowed: it %s", name, why)
		}
		if _, ok := args[name]; ok {
			return nil, nil, fmt.Errorf("argument %q is given more than once", name)
		}
		args[name] = value
	}

	return query, args, nil
}

func datasourceApiCommandRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	path, err := apiCommandPath(d.Get("path").(string))
	if err != nil {
		return diag.FromErr(err)
	}
	query, args, err := apiCommandWords(d.Get("words").([]interface{}))
	if err != nil {
		return diag.FromErr(err)
	}

	res, err := PrintItems(path, query, args, m.(Client))
	if err != nil {
		return diag.FromErr(err)
	}

	result := make([]interface{}, 0, len(res))
	for _, item := range res {
		row := make(map[string]interface{}, len(item))
		for k, v := range item {
			row[k] = v
		}
		result = append(result, row)
	}

	if err := d.Set("result", result); err != nil {
		return diag.FromErr(err)
	}

	d.SetId(UniqueId())

	return nil
}
