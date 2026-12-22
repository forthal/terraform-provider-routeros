package routeros

import (
	"context"
	"fmt"
	"net/url"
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
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "CPU cores the container may use, for example `cpu0,cpu1`.",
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
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "DNS server the container uses when `dns` is not set.",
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
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Set custom DNS servers",
		},
		"domain_name": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Container NIS domain name",
		},
		KeyDynamic: PropDynamicRo,
		"entrypoint": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "An ENTRYPOINT allows to specify executable to run when starting container. Example: /bin/sh",
		},
		"env": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             &schema.Schema{Type: schema.TypeString},
			Description:      "Environment variables of the container, as `KEY=value` (RouterOS 7.21 and later). A value cannot contain a comma.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"env_current": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Environment variables the running container has.",
		},
		"envlist": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "list of environmental variables (configured under /container envs ) to be used with container",
		},
		"file": {
			Type:     schema.TypeString,
			Optional: true,
			// RouterOS takes a new file on an existing container and reads it
			// back, but keeps the image imported from the old one: a new file
			// is a new container.
			ForceNew:     true,
			Description:  "container *tar.gz tarball if the container is imported from a file",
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
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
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
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			ValidateFunc:     ValidationTime,
		},
		"healthcheck_start_period": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time after the start during which failed health checks do not count.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			ValidateFunc:     ValidationTime,
		},
		"healthcheck_timeout": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time after which a health check counts as failed.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
			ValidateFunc:     ValidationTime,
		},
		"hostname": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Container host name",
		},
		"hosts": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Extra `/etc/hosts` entries of the container, as `name:address` (RouterOS 7.21 and later).",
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
			Type:        schema.TypeString,
			Required:    true,
			Description: "veth interface to be used with the container",
		},
		"labels": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Labels of the container (RouterOS 7.26 and later).",
		},
		"layer_dir": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Directory of the image layers, instead of the one in `/container/config`.",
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
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"mounts": {
			Type:        schema.TypeSet,
			Optional:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "Mount lists (the `name` of `routeros_container_mounts`) the container uses.",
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
			// RouterOS refuses a new root directory on an existing container.
			ForceNew:         true,
			Description:      "Used to save container store outside main memory",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"running": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Container state.",
			Default:     true,
		},
		"shell": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Shell that runs `cmd` and `healthcheck_cmd`.",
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
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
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
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "tmpfs mounts of the container, as `dst:size[:mode]`.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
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

		var configured []string
		if v, ok := d.Get("mount").(*schema.Set); ok {
			for _, m := range v.List() {
				configured = append(configured, m.(string))
			}
		}
		diags := MikrotikResourceDataToTerraform(item, resSchema, d)
		if diags.HasError() {
			return diags
		}
		if v, ok := d.Get("mount").(*schema.Set); ok && len(configured) > 0 {
			var read []interface{}
			for _, m := range containerMountsAsConfigured(configured, v.List()) {
				read = append(read, m)
			}
			if err := d.Set("mount", read); err != nil {
				return diag.FromErr(err)
			}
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
		stopContainer(ctx, resSchema, d, m)

		// Run DefaultUpdate.
		diags := ResourceUpdate(ctx, resSchema, d, m)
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

	resDelete := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// Stop container
		stopContainer(ctx, resSchema, d, m)

		// Run DefaultDelete.
		return ResourceDelete(ctx, resSchema, d, m)
	}

	return &schema.Resource{
		CreateContext: resCreate,
		ReadContext:   resRead,
		UpdateContext: resUpdate,
		DeleteContext: resDelete,

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,

		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(10 * time.Minute),
			Delete: schema.DefaultTimeout(1 * time.Minute),
		},
	}
}

func startContainer(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	stopStateConf := &retry.StateChangeConf{
		Pending: []string{"", "pulling", "extracting"},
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
		err = fmt.Errorf("error waiting for container instance (%s) to be pulled: %s", d.Id(), err)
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
		Pending: []string{"", "stopping"},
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

// containerMountsAsConfigured returns the mounts RouterOS read back
// (src:dst:mode), each as the configuration or the state had it: a mount
// given without a mode, src:dst, is read back as src:dst whatever its mode,
// as writing src:dst keeps the mode the router has for it. A mount given
// with a mode is read back as it is, so another mode shows as a change.
func containerMountsAsConfigured(configured []string, read []interface{}) []string {
	without := map[string]bool{}
	with := map[string]bool{}
	for _, m := range configured {
		if _, ok := containerMountMode(m); ok {
			with[m] = true
		} else {
			without[m] = true
		}
	}
	out := make([]string, 0, len(read))
	for _, r := range read {
		m := r.(string)
		if srcDst, ok := containerMountMode(m); ok && without[srcDst] && !with[m] {
			m = srcDst
		}
		out = append(out, m)
	}
	return out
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
