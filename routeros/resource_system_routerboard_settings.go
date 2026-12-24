package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
  "auto-upgrade": "false",
  "boot-device": "nand-if-fail-then-ethernet",
  "boot-protocol": "bootp",
  "cpu-frequency": "800MHz",
  "force-backup-booter": "false",
  "preboot-etherboot": "disabled",
  "preboot-etherboot-server": "any",
  "protected-routerboot": "disabled",
  "reformat-hold-button": "20s",
  "reformat-hold-button-max": "10m",
  "silent-boot": "false"
}
*/

// https://help.mikrotik.com/docs/display/ROS/RouterBOARD#RouterBOARD-Settings
func ResourceSystemRouterboardSettings() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/system/routerboard/settings"),
		MetaId:           PropId(Id),

		"auto_upgrade": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to enable firmware upgrade automatically after the RouterOS upgrade.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"baud_rate": PropNumberNameRw(baudRates, "An option to choose the onboard RS232 speed in bits per second. "+
			"A number or `off`."),
		"boot_delay": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "A delay for a keystroke while booting.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"boot_device": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "An option to choose the way RouterBOOT loads the operating system. Possible values: " +
				"`ethernet`, `flash-boot`, `flash-boot-once-then-nand`, `nand-if-fail-then-ethernet`, `nand-only`, `try-ethernet-once-then-nand`.",
			ValidateFunc:     validation.StringInSlice([]string{"ethernet", "flash-boot", "flash-boot-once-then-nand", "nand-if-fail-then-ethernet", "nand-only", "try-ethernet-once-then-nand", "compact-flash", "try-ethernet-then-compact-flash"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"boot_os": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to choose the booting operating system for CRS3xx series switches. Possible values: `router-os`, `swos`.",
			ValidateFunc:     validation.StringInSlice([]string{"router-os", "swos"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"boot_protocol": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Boot protocol to use. Possible values: `bootp`, `dhcp`.",
			ValidateFunc:     validation.StringInSlice([]string{"bootp", "dhcp"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cpu_frequency": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to change the CPU frequency of the device.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"cpu_mode": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option whether to enter CPU suspend mode in HTL instruction. Possible values: `power-save`, `regular`.",
			ValidateFunc:     validation.StringInSlice([]string{"power-save", "regular"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"disable_pci": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Specific setting for devices with the MT7621 chip. Allows disabling PCI.",
		},
		"enable_jumper_reset": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to enable reset via the onboard jumper.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"enter_setup_on": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to set which key will cause the BIOS to enter configuration mode during boot delay. Possible values: `any-key`, `delete-key`.",
			ValidateFunc:     validation.StringInSlice([]string{"any-key", "delete-key"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"force_backup_booter": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to use the backup RouterBOOT.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"init_delay": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to set a delay before the USB port is initialized. Used for mPCIe modems with RB9xx series devices only.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"memory_frequency": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to change the memory frequency of the device. Values depend on the model.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"memory_data_rate": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to change the memory data rate of the device. Values depend on the model.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"preboot_etherboot": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to enable preboot `etherboot`, which runs before the regular boot device.",
			DiffSuppressFunc: TimeEqual,
		},
		"preboot_etherboot_server": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to instruct `preboot-etherboot` to accept only from the specified Netinstall server.",
			ValidateFunc:     validation.Any(validation.IsIPv4Address, validation.StringInSlice([]string{"any"}, false)),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"protected_routerboot": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "An option to disable any access to the RouterBOOT configuration settings over a console cable and disables the operation of the reset button to change the boot mode (Netinstall will be disabled). Possible values: `disabled`, `enabled`.",
			ValidateFunc:     validation.StringInSlice([]string{"disabled", "enabled"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"reformat_hold_button": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "An option to enable resetting everything by pressing the button at power-on for longer than the " +
				"specified time but less than `reformat_hold_button_max`. From `5s` to `5m` in whole seconds, and at " +
				"least 10 seconds less than `reformat_hold_button_max`. RouterOS cuts off a fraction of a second, so " +
				"every plan would show a change for one. It checks the two together: a value too close to the other one is " +
				"refused, also when the other one is not in the configuration and the router keeps its own.",
			ValidateFunc:     ValidationDurationBetween(5, 300),
			DiffSuppressFunc: TimeEqual,
		},
		"reformat_hold_button_max": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The longest time to hold the button, see `reformat_hold_button`. From `15s` to `10m` in whole " +
				"seconds (RouterOS cuts off a fraction, so every plan would show a change for one), and at least 10 seconds " +
				"more than `reformat_hold_button`, also when that one is not in the configuration.",
			ValidateFunc:     ValidationDurationBetween(15, 600),
			DiffSuppressFunc: TimeEqual,
		},
		"regulatory_domain_ce": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to enable extra-low TX power for high antenna gain devices.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"silent_boot": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "An option to turn off output on the serial console and beeping sounds during booting.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return upgradeNumbersToStrings(&schema.Resource{
		Description: "RouterBOARD settings (`/system/routerboard/settings`).\n\n" +
			"~> **Device mode:** RouterOS locks these settings, except `auto_upgrade`, unless the device mode allows them: " +
			"`routerboard` is `no` in every mode (`home`, `basic`, `advanced`, `rose`) until it is enabled explicitly. " +
			"Until then an apply that changes a setting fails with `failure: not allowed by device-mode` " +
			"(writing the value the router already has goes through). This is RouterOS's own protection, not a provider error, " +
			"and the provider cannot lift it: it needs physical access to the device.\n\n" +
			"To allow the changes, request the update in the RouterOS console, giving only `routerboard=yes` " +
			"(an update that names `mode` replaces every per-feature setting the device mode has):\n\n" +
			"```\n" +
			"/system/device-mode/update routerboard=yes\n" +
			"  update: turn off power or reboot by pressing reset or mode button in 5m to activate changes\n" +
			"```\n\n" +
			"Then confirm it on the device itself within the activation timeout (5 minutes by default, the `activation-timeout` " +
			"parameter of the update): press the reset or mode button, or do a cold reboot by unplugging the power. A regular " +
			"reboot (`/system/reboot`) cancels the update, and some end-of-life devices take only a power cycle. The device " +
			"reboots after the confirmation. RouterOS allows three update requests without a confirmation (`attempt-count`); " +
			"`/system/device-mode/update` with no arguments cancels a pending one. Check the result:\n\n" +
			"```\n" +
			"/system/device-mode/print config\n" +
			"              mode: advanced\n" +
			"  allowed-versions: 7.24.4..7.*,7.23.7..7.23.*,6.49.22..6.49.*\n" +
			"         container: yes\n" +
			"       routerboard: yes\n" +
			"```\n\n" +
			"`print config` lists only the settings that differ from the mode's defaults: this is a hAP ax3 on RouterOS 7.25.3, " +
			"which has `container` enabled too, with `attempt-count: 0` in `/system/device-mode/print`. " +
			"See [Device mode](https://manual.mikrotik.com/docs/system-information-and-utilities/device-mode/#change-device-mode) " +
			"in the RouterOS manual.",
		CreateContext: DefaultSystemCreate(resSchema),
		ReadContext:   DefaultSystemRead(resSchema),
		UpdateContext: DefaultSystemUpdate(resSchema),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}, "baud_rate")
}
