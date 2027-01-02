package routeros

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// https://help.mikrotik.com/docs/pages/viewpage.action?pageId=2555971
func ResourceFile() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/file"),
		MetaId:           PropId(Id),

		"contents": {
			Type:      schema.TypeString,
			ForceNew:  true,
			Optional:  true,
			Sensitive: true,
			Description: "The actual content of the file. A change creates the file again. Removing it from the " +
				"configuration leaves the file as it is, also after an import; `\"\"` empties the file. RouterOS " +
				"does not return the content of a file of 4096 bytes or more: a change made on the router is " +
				"not seen, and `\"\"` does not empty such a file after an import.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"creation_time": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "A time when the file was created",
		},
		"last_modified": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "A time when the file was modified",
		},
		KeyName: {
			Type:     schema.TypeString,
			Required: true,
			Description: "Name of the file. RouterOS stores it without a leading `/` and with one `/` between " +
				"directories (`//dir//a.txt` is `dir/a.txt`); a name written either way shows no change.",
			DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
				return old != "" && fileName(old) == fileName(new)
			},
		},
		"package_architecture": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Architecture that package is built for. Applies only to RouterOS \".npk\" files",
		},
		"package_built_time": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "A time when the package was built. Applies only to RouterOS \".npk\" files",
		},
		"package_name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Name of the installable package. Applies only to RouterOS \".npk\" files",
		},
		"package_version": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "A version of the installable package. Applies only to RouterOS \".npk\" files",
		},
		"size": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "File size in bytes",
		},
		"type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Type of the file. For folders, the file type is the directory",
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: fileUpdate(resSchema),
		DeleteContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			metadata := GetMetadata(resSchema)

			id, err := dynamicIdLookup(metadata.IdType, metadata.Path, m.(Client), d)
			if err != nil {
				if err != errorNoLongerExists {
					ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgDelete, err))
					return diag.FromErr(err)
				}

				// We inform the user that the resource no longer exists.
				d.SetId("")
				return diag.Diagnostics{
					diag.Diagnostic{
						Severity: diag.Warning,
						Summary:  errorNoLongerExists.Error(),
					},
				}
			}

			if diags := fileDelete(ctx, id, m); diags.HasError() {
				ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgDelete, err))
				return diags
			}

			d.SetId("")
			return nil
		},

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

// fileUpdate updates a file and, after a rename, finds it again by its new
// name: RouterOS makes the id of a file from its name, so a renamed file gets
// another id and the old one is no longer found. ForceNew would not do: it
// creates the file again from contents, and a file the configuration gives no
// contents would come back empty. RouterOS shows no contents of a file of
// 4096 bytes or more, so such a file stays in the plan without them.
//
// The update is the set command on both transports. A REST PATCH of
// /file/<id> renames the file, then reads it back by the old id and answers
// 404.
//
// When an update returns an error, the SDK saves the planned values in the
// state unless d.Partial is on. A rename that RouterOS refuses would then
// leave the refused name in the state, so the state keeps its values until
// the update succeeds.
func fileUpdate(s map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		d.Partial(true)
		item, metadata := TerraformResourceDataToMikrotik(s, d)
		// New contents are a new file, so these are the ones read from the router.
		delete(item, "contents")
		c := m.(Client)

		id, err := dynamicIdLookup(metadata.IdType, metadata.Path, c, d)
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPatch, err))
			return diag.FromErr(err)
		}

		if c.GetTransport() == TransportREST {
			item[".id"] = id
			err = c.SendRequest(crudPost, &URL{Path: metadata.Path + "/set"}, item, nil)
		} else {
			_, err = UpdateItem(&ItemId{Id, id}, metadata.Path, item, c)
		}
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPatch, err))
			return diag.FromErr(err)
		}

		if d.HasChange(KeyName) {
			name := fileName(d.Get(KeyName).(string))
			id, err := fileIdByName(ctx, name, c)
			if err != nil {
				ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPatch, err))
				return diag.Errorf("%v; the next refresh drops the file from the state, import it by its new name "+
					"(terraform import <address> %q)", err, name)
			}
			d.SetId(id)
		}

		d.Partial(false)
		return ResourceRead(ctx, s, d, m)
	}
}

// reSlashes matches a run of slashes in a file name.
var reSlashes = regexp.MustCompile(`/+`)

// fileName returns a file name as RouterOS stores it: without a leading
// slash and with one slash between directories.
func fileName(name string) string {
	return strings.TrimPrefix(reSlashes.ReplaceAllString(name, "/"), "/")
}

// fileIdByName returns the id of the one file with the name, written as
// RouterOS stores it (fileName). The print sends the name in the request body
// over REST. A request that fails on the way to the router is tried again
// until fileLookupTimeout: the file is already renamed, and without its new
// id the state loses it. An error the router reports is not.
func fileIdByName(ctx context.Context, name string, c Client) (string, error) {
	name = fileName(name)
	var res []MikrotikItem
	err := retry.RetryContext(ctx, fileLookupTimeout, func() *retry.RetryError {
		var err error
		if res, err = PrintItems("/file", []string{KeyName + "=" + name}, nil, c); err != nil {
			if transportError(err) {
				return retry.RetryableError(err)
			}
			return retry.NonRetryableError(err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("the file was renamed to %q, but finding it failed: %w", name, err)
	}

	var ids []string
	for _, f := range res {
		if f[KeyName] == name {
			ids = append(ids, f.GetID(Id))
		}
	}

	switch len(ids) {
	case 0:
		return "", fmt.Errorf("the file was renamed to %q, but no file with that name was found", name)
	case 1:
		if ids[0] != "" {
			return ids[0], nil
		}
		return "", fmt.Errorf("the file %q has no id", name)
	default:
		return "", fmt.Errorf("the file was renamed to %q, but %d files with that name were found", name, len(ids))
	}
}

// fileLookupTimeout is how long a lookup or a removal after a change on the
// router is tried again when it fails (fileIdByName, retryUntilSettled).
var fileLookupTimeout = 10 * time.Second

// settleTime is how long retryUntilSettled looks for what a failed request may
// still bring about.
var settleTime = 5 * time.Second

// retryUntilSettled calls f until it reports that it is done, or returns an
// error that is not to be tried again. After a request that failed, RouterOS may
// still carry it out, so then f has to report nothing for settleTime; otherwise
// once is enough. An interrupted Terraform does not stop it.
func retryUntilSettled(ctx context.Context, failed bool, f func() (done bool, err *retry.RetryError)) error {
	var settled time.Time
	timeout := fileLookupTimeout
	if failed {
		settled = time.Now().Add(settleTime)
		timeout += settleTime
	}
	return retry.RetryContext(context.WithoutCancel(ctx), timeout, func() *retry.RetryError {
		done, err := f()
		if err == nil && !done && time.Now().Before(settled) {
			return retry.RetryableError(errors.New("nothing yet"))
		}
		return err
	})
}

// transportError is true for an error on the way to the router or back (a
// connection refused, reset or timed out), and false for one the router
// reports: a !trap of the API, an error status of REST.
func transportError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

func fileCreate(ctx context.Context, name, contents string, m interface{}) (id string, diags diag.Diagnostics) {
	res, err := CreateItem(ctx, MikrotikItem{"name": name, "contents": contents}, "/file", m.(Client))
	if err != nil {
		ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPut, err))
		diags = diag.FromErr(err)
		return
	}

	id = res.GetID(Id)
	if id == "" { // The answer of REST can be cut off.
		// Without .proplist the reply has the contents.
		files, err := PrintItems("/file", []string{KeyName + "=" + fileName(name)}, MikrotikItem{".proplist": ".id,name"}, m.(Client))
		if err != nil {
			return "", diag.FromErr(err)
		}
		files = slices.DeleteFunc(files, func(f MikrotikItem) bool { return f[KeyName] != fileName(name) })
		if len(files) == 1 { // As in createdItem: with two, one was there before.
			id = files[0].GetID(Id)
		}
	}
	if id == "" {
		diags = diag.Diagnostics{
			diag.Diagnostic{
				Severity: diag.Error,
				Summary:  "The file ID was not found in the response",
			},
		}
		return
	}

	return
}

func fileDelete(ctx context.Context, id string, m interface{}) diag.Diagnostics {
	if id == "" {
		return diag.FromErr(errEmptyId)
	}

	url := &URL{Path: "/file"}

	var data MikrotikItem

	if m.(Client).GetTransport() == TransportREST {
		url.Path += "/remove"
		data = MikrotikItem{".id": id}
	} else {
		url.Query = []string{"=.id=" + id}
	}

	if err := m.(Client).SendRequest(crudRemove, url, data, nil); err != nil {
		ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgDelete, err))
		return diag.FromErr(err)
	}
	return nil
}

// fileRemoveTemporary removes a file that the provider wrote for a command, if RouterOS has not removed it
// itself. It looks for the file by name, so it also finds one whose creation failed on the way back; failed tells
// that something did, and the file may still show up. A list or a removal that fails is tried again, also when
// Terraform is interrupted: the file may be a private key.
func fileRemoveTemporary(ctx context.Context, name string, failed bool, c Client) error {
	seen := false
	return retryUntilSettled(ctx, failed, func() (bool, *retry.RetryError) {
		// Without .proplist the reply has the contents.
		files, err := PrintItems("/file", []string{KeyName + "=" + name}, MikrotikItem{".proplist": ".id,name"}, c)
		if err != nil {
			return false, retry.RetryableError(err)
		}
		for _, f := range files {
			if f[KeyName] != name {
				continue
			}
			seen = true
			if diags := fileDelete(ctx, f.GetID(Id), c); diags.HasError() {
				return false, retry.RetryableError(errors.New(diags[0].Summary))
			}
		}
		return seen, nil
	})
}
