package routeros

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*3",
    "arch": "amd64",
    "interface": "veth1",
    "mounts": "",
    "name": "76e7fc0c-e2c0-4b8c-b3b0-4c985c496a90",
    "os": "linux",
    "repo": "registry-1.docker.io/adguard/adguardhome:latest",
    "root-dir": "sata4-part1/docker/adg",
    "status": "stopped",
    "workdir": "/opt/adguardhome/work"
  }
*/

// https://help.mikrotik.com/docs/display/ROS/Container#Container-Properties
func ResourceContainer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/container"),
		MetaId:           PropId(Id),
		// The state flags are read into status and running (containerStatus).
		MetaSkipFields: PropSkipFields("running", "starting", "starting_with_healthcheck", "stopped", "stopping",
			"deleting", "extracting", "downloading/extracting", "download/extract failed", "healthy", "unhealthy",
			"passed_devs", "config_json"),

		"arch": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The architecture of the container image",
		},
		"restart_interval": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Specify an interval at which Container will be restarted on Container failure.",
			DiffSuppressFunc: TimeEqual,
		},
		"check_certificate": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Enables trust chain validation from local certificate store.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cmd": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "The main purpose of a CMD is to provide defaults for an executing container. These defaults can include an executable, or they can omit the executable, in which case you must specify an ENTRYPOINT instruction as well.",
		},
		"check_update_result": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Result of the last check for a newer remote image (RouterOS 7.26 and later).",
		},
		KeyComment: PropCommentRw,
		"container_size": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Disk space the container uses.",
		},
		"cpu_list": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "CPU cores the container may use, for example `cpu0`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cpu_usage": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Current CPU usage of the container, in percent.",
		},
		"data_size": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Disk space the container's data uses.",
		},
		"default_cmd": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The CMD of the image.",
		},
		"default_dns": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "DNS servers the container uses when `dns` is not set, in order of use. RouterOS sets them itself and " +
				"ignores a value written here, so a value shows a change in every plan: use `dns` instead.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"default_entrypoint": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The ENTRYPOINT of the image.",
		},
		"default_healthcheck_cmd": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The health check command of the image.",
		},
		"default_healthcheck_interval": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The health check interval of the image.",
		},
		"default_healthcheck_retries": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "The health check retries of the image.",
		},
		"default_healthcheck_start_interval": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The health check start interval of the image.",
		},
		"default_healthcheck_start_period": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The health check start period of the image.",
		},
		"default_healthcheck_timeout": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The health check timeout of the image.",
		},
		"default_shell": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The shell of the image.",
		},
		"default_stop_signal": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The stop signal of the image.",
		},
		"default_user": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The user of the image.",
		},
		"default_workdir": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The working directory of the image.",
		},
		"devices": {
			Type:        schema.TypeSet,
			Optional:    true,
			Description: "Passes through physical device to the container.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"dns": {
			Type:             schema.TypeList,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "Custom DNS servers of the container, in order of use.",
			DiffSuppressFunc: PrefixListEqual,
		},
		"domain_name": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Container NIS domain name",
		},
		KeyDynamic: PropDynamicRo,
		"entrypoint": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     SecretListElem(),
			Description: "The executable to run when starting the container, and its arguments, for example " +
				"`[\"/bin/sh\", \"-c\"]`.",
		},
		"env": {
			Type:             schema.TypeSet,
			Optional:         true,
			Sensitive:        true,
			Elem:             SecretListElem(),
			Description:      "Environment variables of the container, as `KEY=value` (RouterOS 7.21 and later). A value cannot contain a comma.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"env_current": {
			Type:        schema.TypeString,
			Computed:    true,
			Sensitive:   true,
			Description: "Environment variables the running container has.",
		},
		"envlist": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "Lists of environment variables (configured under `/container/envs`) the container uses, " +
				"in order.",
		},
		"file": {
			Type:     schema.TypeString,
			Optional: true,
			// RouterOS takes a new file on an existing container and reads it
			// back, but keeps the image imported from the old one: a new file
			// is a new container. RouterOS reads the file back as written
			// (t012a.tar, //t012a.tar) and refuses one with a single leading
			// slash, so there is no other form to compare.
			ForceNew: true,
			Description: "container *tar.gz tarball if the container is imported from a file. A change replaces the container: " +
				"RouterOS removes the old one, and with it its `root_dir` and whatever the container wrote there, then adds the " +
				"new one from the new file (a `root_dir` that stays the same is taken again). Keep persistent data on a `mount`, " +
				"and use `lifecycle { prevent_destroy = true }` to block the replacement.",
			ExactlyOneOf: []string{"file", "remote_image"},
		},
		"healthcheck_cmd": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Command that checks the health of the container.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"healthcheck_interval": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Interval between health checks.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationTime,
		},
		"healthcheck_retries": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Failed health checks after which the container is unhealthy.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"healthcheck_start_interval": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Interval between health checks during the start period.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationTime,
		},
		"healthcheck_start_period": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time after the start during which failed health checks do not count.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationTime,
		},
		"healthcheck_timeout": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time after which a health check counts as failed.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationTime,
		},
		"hostname": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Container host name",
		},
		"hosts": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "Extra `/etc/hosts` entries of the container, as `name:address`, in order (RouterOS 7.21 " +
				"and later).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"ignore_remote_image_change": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Keep the downloaded image when the remote image changes.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"image_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SHA-256 of the image in use.",
		},
		"image_labels": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Labels of the image (RouterOS 7.26 and later).",
		},
		"interface": {
			Type:        schema.TypeList,
			Required:    true,
			MinItems:    1,
			Elem:        ListElem(),
			Description: "veth interfaces of the container, in order.",
		},
		"labels": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        TextListElem(),
			Description: "Labels of the container (RouterOS 7.26 and later).",
		},
		"layer_dir": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			Description: "Directory of the image layers, instead of the one in `/container/config`. RouterOS reads it back " +
				"as an absolute path (`usb1/layers` as `/usb1/layers`), which is the same value. RouterOS cannot change it, so " +
				"another directory replaces the container: RouterOS removes the old one and, with it, its `root_dir` and " +
				"whatever the container wrote there. Keep persistent data on a `mount`, and use " +
				"`lifecycle { prevent_destroy = true }` to block the replacement. Releases up to 2.14 did not replace the " +
				"container, so review the first plan after an upgrade from them. A directory that is not known before the apply " +
				"plans no replacement: if it turns out to be another one, the apply stops with an error (`inconsistent final " +
				"plan`) that changes nothing on the container, and the next plan shows the replacement. RouterOS leaves the " +
				"old layer directory behind. Leaving the attribute out, or empty, keeps the container and its directory. A " +
				"container that was added without `layer_dir` has none of its own: any directory, also the one of " +
				"`/container/config`, replaces it. Leave the attribute out to keep such a container.",
			DiffSuppressFunc: containerDirEqual,
		},
		"layers": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Layer directories of the image.",
		},
		"logging": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "if set to yes, all container-generated output will be shown in the RouterOS log",
		},
		"memory_high": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "RAM usage limit in bytes for a specific container (string value).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"memory_current": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "Memory the container uses, in bytes.",
		},
		"memory_max": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Hard memory limit of the container, in bytes, or `unlimited`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"mount": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
			Description: "Mounts of the container, as `src:dst[:ro|rw]`, without a `routeros_container_mounts` list (RouterOS 7.21 and later). " +
				"RouterOS reads each back with its mode: a mount given without one keeps the mode the router has for it " +
				"(`rw` for a new one) and plans no change, while a mount given with a mode shows any other mode as a change.",
			DiffSuppressFunc: containerMountsEqual,
		},
		"mounts": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "Mount lists (the `name` of `routeros_container_mounts`) the container uses, in " +
				"order: a mount hides the earlier ones at or below its destination.",
		},
		"name": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Name of the container. RouterOS picks one when it is not set.",
		},
		"os": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The OS of the container image",
		},
		"privileged": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Run the container with extended privileges.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"remote_image": {
			Type:         schema.TypeString,
			Optional:     true,
			ForceNew:     true,
			Description:  "The container image name to be installed if an external registry is used (configured under /container/config set registry-url=...)",
			ExactlyOneOf: []string{"file", "remote_image"},
			DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
				if old == "" {
					return false
				}

				if AlwaysPresentNotUserProvided(k, old, new, d) {
					return true
				}

				// Checking the presence of a tag:
				// ~ remote_image = "traefik/whoami:latest" -> "traefik/whoami" # forces replacement
				return old == new || old == new+":latest"
			},
		},
		"restart_count": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "How many times the container was restarted.",
		},
		"restart_max_count": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Restarts after which RouterOS stops restarting the container; 0 means no limit.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"restart_policy": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "When RouterOS restarts the container.",
			ValidateFunc:     validation.StringInSlice([]string{"always", "no", "on-failure"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"root_dir": {
			Type:     schema.TypeString,
			Optional: true,
			// RouterOS takes a new root directory on an existing container and
			// reads it back, but keeps the one the container was added with.
			ForceNew: true,
			Description: "Used to save container store outside main memory. RouterOS reads it back as an absolute path " +
				"(`usb1/app/` as `/usb1/app`), which is the same value. A change replaces the container: RouterOS removes the " +
				"old one and, with it, its root directory and whatever the container wrote there. Keep persistent data on a " +
				"`mount`, and use `lifecycle { prevent_destroy = true }` to block the replacement.",
			DiffSuppressFunc: NotUserProvidedOr(containerDirEqual),
		},
		"running": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Container state.",
			Default:     true,
		},
		"shell": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     TextListElem(),
			Description: "Shell that runs `cmd` and `healthcheck_cmd`, and its arguments, for example `[\"/bin/sh\", " +
				"\"-c\"]`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"shm_size": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Size of `/dev/shm` in bytes, or `unlimited`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"start_on_boot": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Start the container on boot",
		},
		"status": {
			Type:     schema.TypeString,
			Computed: true,
			Description: "The status of the container: `running`, `stopped`, `starting`, `stopping`, `extracting`, " +
				"`deleting` or `error`.",
		},
		"stop_signal": {
			Type:        schema.TypeString,
			Optional:    true,
			Default:     "15-SIGTERM",
			Description: "Signal to stop the container.",
		},
		"stop_on_unhealthy": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Stop the container when it becomes unhealthy.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"stop_time": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time to wait after the stop signal before the container is killed.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationTime,
		},
		"swap_current": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "Swap the container uses, in bytes.",
		},
		"swap_max": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Swap limit of the container, in bytes, or `unlimited`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"tag": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The tag of the container image",
		},
		"tmpfs": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     ListElem(),
			Description: "tmpfs mounts of the container, as `dst[:size[:mode]]`, for example `/tmp:64M:01777` " +
				"(RouterOS takes a mode without a leading 0 as decimal). Leaving the attribute out " +
				"does not change them on the router: write `[]` to remove them.",
			DiffSuppressFunc: NotUserProvidedOr(containerTmpfsEqual),
		},
		"user": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Sets the username used",
		},
		"workdir": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "The working directory for cmd entrypoint",
		},
	}

	resRead := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata := GetMetadata(resSchema)
		res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgGet, err))
			return diag.FromErr(err)
		}
		// Resource not found.
		if len(*res) == 0 {
			d.SetId("")
			return nil
		}
		item := (*res)[0]
		d.SetId(item.GetID(metadata.IdType))

		diags := MikrotikResourceDataToTerraform(item, resSchema, d)
		if diags.HasError() {
			return diags
		}

		// RouterOS reports the state as flags (running, stopped, ...); the
		// releases before 7.21 reported a status field.
		status := containerStatus(item)
		d.Set("status", status)
		d.Set("running", status == "running")

		// Releases that do not report remote-image: derive it from the tag.
		_, hasRemoteImage := item["remote-image"]
		tag, ok := d.Get("tag").(string)
		if ok && tag != "" && !hasRemoteImage {
			// Get Registry URL.
			res, err := ReadItems(nil, "/container/config", m.(Client))
			if err != nil {
				ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPut, err))
				return diag.FromErr(err)
			}

			if len(*res) == 0 {
				return diag.Diagnostics{
					diag.Diagnostic{
						Severity: diag.Error,
						Summary:  "Failed to retrieve the URL of the container registry, the response is empty",
					},
				}
			}

			registryUrl, ok := (*res)[0]["registry-url"]
			if !ok {
				// Key name for an unspecified registry.
				registryUrl, ok = (*res)[0]["assumed-registry-url"]
				if !ok {
					return diag.Diagnostics{
						diag.Diagnostic{
							Severity: diag.Error,
							Summary:  "The `registry-url` was not found in the response",
						},
					}
				}
			}

			u, err := url.Parse(registryUrl)
			if err != nil {
				return diag.FromErr(err)
			}

			// Remove http(s); host:port; path...
			for _, item := range []string{u.Scheme, u.Host, u.Path} {
				tag = strings.TrimPrefix(tag, item)
			}
			// Remove (:////)adguard/adguardhome:latest
			tag = strings.TrimLeft(tag, ":/")

			d.Set("remote_image", strings.TrimPrefix(tag, registryUrl))
		}

		return diags
	}

	resCreate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// Run DefaultCreate.
		diags := ResourceCreate(ctx, resSchema, d, m)
		if diags.HasError() {
			return diags
		}

		if d.Get("running").(bool) {
			if diags := startContainer(ctx, resSchema, d, m); diags.HasError() {
				return diags
			}
		}

		return resRead(ctx, d, m)
	}

	resUpdate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// A container is changed while it is stopped.
		status, diags := readContainerStatus(resSchema, d, m)
		if diags.HasError() {
			return diags
		}
		ran := status == "running" || status == "starting"
		stopDiags := stopContainer(ctx, resSchema, d, m)

		// Run DefaultUpdate.
		diags = ResourceUpdate(ctx, resSchema, d, m)
		if diags.HasError() {
			// It ran before the update RouterOS refused: do not leave it stopped.
			if ran {
				diags = append(diags, stopDiags...)
				diags = append(diags, restartContainer(ctx, resSchema, d, m)...)
			}
			return diags
		}
		if d.Get("running").(bool) {
			if diags := startContainer(ctx, resSchema, d, m); diags.HasError() {
				return diags
			}
		}

		return resRead(ctx, d, m)
	}

	resDelete := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// Stop container
		stopContainer(ctx, resSchema, d, m)

		// Run DefaultDelete.
		return ResourceDelete(ctx, resSchema, d, m)
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: resCreate,
		ReadContext:   resRead,
		UpdateContext: resUpdate,
		DeleteContext: resDelete,
		CustomizeDiff: containerLayerDirReplaces,

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(1 * time.Minute),
		},
	}, "cpu_list", "default_dns", "dns", "entrypoint", "envlist", "hosts", "interface", "labels", "shell", "tmpfs")
}

func startContainer(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	stopStateConf := &retry.StateChangeConf{
		Pending: []string{"", "pulling", "extracting", "stopping"},
		Target:  []string{"stopped"},
		Refresh: func() (result interface{}, state string, err error) {
			metadata := GetMetadata(s)

			res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
			if err != nil || res == nil || len(*res) == 0 {
				return nil, "", err
			}

			return res, containerStatus((*res)[0]), nil
		},
		Timeout: d.Timeout(schema.TimeoutCreate),
	}
	_, err := stopStateConf.WaitForStateContext(ctx)
	if err != nil {
		err = fmt.Errorf("error waiting for container instance (%s) to be pulled or stopped: %s", d.Id(), err)
		return diag.FromErr(err)
	}

	item := MikrotikItem{Id.String(): d.Id()}

	// Start container
	var resUrl = &URL{
		Path: s[MetaResourcePath].Default.(string),
	}
	if m.(Client).GetTransport() == TransportREST {
		resUrl.Path += "/start"
	}

	err = m.(Client).SendRequest(crudStart, resUrl, item, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	startStateConf := &retry.StateChangeConf{
		Pending: []string{"", "stopped", "starting"},
		Target:  []string{"running"},
		Refresh: func() (result interface{}, state string, err error) {
			metadata := GetMetadata(s)

			res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
			if err != nil || res == nil || len(*res) == 0 {
				return nil, "", err
			}

			return res, containerStatus((*res)[0]), nil
		},
		Timeout: d.Timeout(schema.TimeoutCreate),
	}
	_, err = startStateConf.WaitForStateContext(ctx)
	if err != nil {
		err = fmt.Errorf("error waiting for container instance (%s) to be started: %s", d.Id(), err)
		return diag.FromErr(err)
	}

	return nil
}

func stopContainer(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	item := MikrotikItem{Id.String(): d.Id()}

	var resUrl = &URL{
		Path: s[MetaResourcePath].Default.(string),
	}
	if m.(Client).GetTransport() == TransportREST {
		resUrl.Path += "/stop"
	}

	err := m.(Client).SendRequest(crudStop, resUrl, item, nil)
	if err != nil {
		return diag.FromErr(err)
	}

	stopStateConf := &retry.StateChangeConf{
		Pending: []string{"", "starting", "running", "stopping"},
		Target:  []string{"stopped"},
		Refresh: func() (result interface{}, state string, err error) {
			metadata := GetMetadata(s)

			res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
			if err != nil || res == nil || len(*res) == 0 {
				return nil, "", err
			}

			return res, containerStatus((*res)[0]), nil
		},
		Timeout: d.Timeout(schema.TimeoutDelete),
	}
	_, err = stopStateConf.WaitForStateContext(ctx)
	if err != nil {
		err = fmt.Errorf("error waiting for container instance (%s) to be stopped: %s", d.Id(), err)
		return diag.FromErr(err)
	}
	return nil
}

// restartContainer starts a container that ran before an update RouterOS
// refused, unless the stop before the update has failed and it still runs. It
// waits for a stop that takes longer than the update did.
func restartContainer(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	status, diags := readContainerStatus(s, d, m)
	if !diags.HasError() && status != "running" && status != "starting" {
		diags = startContainer(ctx, s, d, m)
	}
	if diags.HasError() {
		diags = append(diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  "The container was stopped for the update that failed, and starting it again failed, too",
		}}, diags...)
	}
	return diags
}

// readContainerStatus returns the state of the container on the router, none
// when it is gone.
func readContainerStatus(s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) (string, diag.Diagnostics) {
	metadata := GetMetadata(s)
	res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
	if err != nil {
		return "", diag.FromErr(err)
	}
	if len(*res) == 0 {
		return "", nil
	}
	return containerStatus((*res)[0]), nil
}

// containerStatus returns the state of a container. RouterOS reports it as
// flags (running=true, stopped=true, ...); older releases had a status field.
func containerStatus(item MikrotikItem) string {
	flag := func(names ...string) bool {
		for _, n := range names {
			if BoolFromMikrotikJSON(item[n]) {
				return true
			}
		}
		return false
	}
	switch {
	case flag("download/extract failed"):
		return "error"
	case flag("downloading/extracting", "extracting"):
		return "extracting"
	case flag("deleting"):
		return "deleting"
	case flag("stopping"):
		return "stopping"
	case flag("starting", "starting-with-healthcheck"):
		return "starting"
	case flag("running"):
		return "running"
	case flag("stopped"):
		return "stopped"
	}
	return item["status"]
}

// containerDirEqual compares two forms of the same directory: RouterOS reads
// usb1/app, /usb1/app/ and //usb1//app back as /usb1/app. An attribute that is
// not in the configuration shows a change.
func containerDirEqual(_, old, new string, _ *schema.ResourceData) bool {
	return containerDirForm(old) == containerDirForm(new)
}

// containerLayerDirReplaces replaces a container for another layer directory:
// RouterOS ignores a new one on an existing container, or refuses it ("cannot
// change layer-dir") if the container was added without one. The replacement
// deletes the root directory, so a directory that is not known yet, and may be
// the same, does not plan it, as ForceNew in the schema would.
func containerLayerDirReplaces(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	// HasChange is true for a directory that is only written in another form (DiffSuppressFunc).
	changed := len(d.GetChangedKeysPrefix("layer_dir")) > 0
	if d.Id() == "" || !changed || !d.NewValueKnown("layer_dir") {
		return nil
	}
	return d.ForceNew("layer_dir")
}

// containerDirForm is a directory as RouterOS reads it back.
func containerDirForm(dir string) string {
	if dir == "" {
		return ""
	}
	var parts []string
	for _, p := range strings.Split(dir, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return "/" + strings.Join(parts, "/")
}

// containerMountsEqual suppresses a diff of mount that is not configured,
// and one between two sets of the same mounts: the SDK calls it for every
// key of the set (mount.# and each element), so it compares the whole sets,
// old (the state) and new (the configuration), mount by mount.
func containerMountsEqual(k, old, new string, d *schema.ResourceData) bool {
	if AlwaysPresentNotUserProvided(k, old, new, d) {
		return true
	}
	o, n := d.GetChange("mount")
	os, ok1 := o.(*schema.Set)
	ns, ok2 := n.(*schema.Set)
	if !ok1 || !ok2 {
		return false
	}
	return containerSetsEqual(os.List(), ns.List(), containerMountEqual)
}

// containerSetsEqual tells whether each mount of one set has its match in the
// other (equal), one to one.
func containerSetsEqual(old, new []interface{}, equal func(old, new string) bool) bool {
	if len(old) != len(new) {
		return false
	}
	used := make([]bool, len(old))
next:
	for _, n := range new {
		for i, o := range old {
			if !used[i] && equal(o.(string), n.(string)) {
				used[i] = true
				continue next
			}
		}
		return false
	}
	return true
}

// containerMountEqual tells whether two forms of a mount with the same
// src:dst are the same to RouterOS: a mount written without a mode keeps the
// mode the router has for it (rw for a new one), and RouterOS reads it back
// with that mode, so src:dst matches src:dst:ro and src:dst:rw. Two modes
// that differ are a change.
func containerMountEqual(old, new string) bool {
	if old == new {
		return true
	}
	o, oMode := containerMountMode(old)
	n, nMode := containerMountMode(new)
	return o == n && (!oMode || !nMode)
}

// containerMountMode splits the mode off a mount, src:dst:ro or src:dst:rw,
// and returns src:dst; ok is false for a mount without a mode.
func containerMountMode(m string) (srcDst string, ok bool) {
	i := strings.LastIndex(m, ":")
	if i <= 0 || strings.Count(m, ":") < 2 {
		return m, false
	}
	if mode := m[i+1:]; mode != "ro" && mode != "rw" {
		return m, false
	}
	return m[:i], true
}

// containerTmpfsEqual suppresses a diff between two sets of the same tmpfs
// mounts (see containerMountsEqual).
func containerTmpfsEqual(k, old, new string, d *schema.ResourceData) bool {
	if !configuredAndKnown(d, "tmpfs") {
		return false
	}
	o, n := d.GetChange("tmpfs")
	os, ok1 := o.(*schema.Set)
	ns, ok2 := n.(*schema.Set)
	return ok1 && ok2 && containerSetsEqual(os.List(), ns.List(), containerTmpfsMountEqual)
}

// containerTmpfsMountEqual tells whether two forms of a tmpfs mount,
// dst[:size[:mode]], are the same to RouterOS: it reads the size back in
// bytes (64M as 67108864) and the mode in octal with a leading 0 (1777, which
// it takes as decimal, as 03361), and picks both when they are not given.
func containerTmpfsMountEqual(old, new string) bool {
	o, n := strings.SplitN(old, ":", 3), strings.SplitN(new, ":", 3)
	if o[0] != n[0] {
		return false
	}
	for i, parse := range []func(string) (int64, error){
		func(s string) (int64, error) { v, err := ParseByteValues(strings.ToUpper(s)); return int64(v), err },
		func(s string) (int64, error) { return strconv.ParseInt(s, 0, 32) },
	} {
		if len(o) <= i+1 || len(n) <= i+1 {
			return true
		}
		if a, b := o[i+1], n[i+1]; a != b {
			av, err1 := parse(a)
			bv, err2 := parse(b)
			if err1 != nil || err2 != nil || av != bv {
				return false
			}
		}
	}
	return true
}
