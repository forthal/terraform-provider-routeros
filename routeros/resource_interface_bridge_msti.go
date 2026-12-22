package routeros

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "bridge": "bridge",
    "disabled": "false",
    "dynamic": "false",
    "identifier": "1",
    "priority": "0x1000",
    "vlan-mapping": "10-12,14"
  }
*/

// ResourceInterfaceBridgeMsti https://help.mikrotik.com/docs/spaces/ROS/pages/21725254/Spanning+Tree+Protocol
func ResourceInterfaceBridgeMsti() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/bridge/msti"),
		MetaId:           PropId(Id),

		"bridge": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Bridge the instance belongs to. It needs `protocol_mode = \"mstp\"` and " +
				"`vlan_filtering = true`.",
		},
		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"identifier": {
			Type:         schema.TypeInt,
			Required:     true,
			Description:  "Number of the instance, from 1 to 31.",
			ValidateFunc: validation.IntBetween(1, 31),
		},
		"priority": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Priority of the bridge in the election of the regional root bridge of the instance, in steps " +
				"of 4096: `0x0000`, `0x1000` to `0xf000`, or the same as a decimal number. Removing it from the " +
				"configuration does not change it on the router.",
			ValidateFunc:     validateMstiPriority,
			DiffSuppressFunc: HexEqual,
		},
		"vlan_mapping": {
			Type:     schema.TypeSet,
			Required: true,
			MinItems: 1,
			Elem:     ListElemFunc(validateVlanRange),
			Description: "VLAN IDs of the instance, as numbers and ranges: `[\"10-19\", \"30\"]`. The mapping must be the " +
				"same on all bridges of the MSTP region, and a VLAN belongs to one instance only.",
			// RouterOS sorts and joins them: 10,11,12,14 becomes 10-12,14.
			DiffSuppressFunc: vlanRangesEqual,
		},
	}

	read := readAnew(resSchema, DefaultRead(resSchema))

	return &schema.Resource{
		Description: "A spanning tree instance (MSTI) of a bridge with MSTP: a group of VLANs with a regional root " +
			"bridge and a path of its own. A change of the priority or of the VLANs can block ports for a moment, while " +
			"the spanning tree settles.",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: deleteStatic(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}

// reMstPriority is a decimal or a hexadecimal number. RouterOS reads 010 as
// octal, and takes neither 0X10 nor the 0b10 and 0x1_0 of Go.
var reMstPriority = regexp.MustCompile(`^(0|[1-9][0-9]*|0x[0-9a-fA-F]+)$`)

func validateMstiPriority(i interface{}, k string) ([]string, []error) {
	v := i.(string)
	if n, err := strconv.ParseUint(v, 0, 16); err != nil || n%0x1000 != 0 || !reMstPriority.MatchString(v) {
		return nil, []error{fmt.Errorf("expected %s to be a multiple of 4096 (0x1000) from 0 to 61440 (0xf000), got %q",
			k, v)}
	}
	return nil, nil
}

// reVlanRange has no leading zeros: RouterOS reads 010 as octal, VLAN 8.
var reVlanRange = regexp.MustCompile(`^[1-9][0-9]*(-[1-9][0-9]*)?$`)

// parseVlanRange reads a VLAN ID or a range of them ("10", "10-19").
func parseVlanRange(v string) (first, last int, err error) {
	from, to, isRange := strings.Cut(v, "-")
	if !isRange {
		to = from
	}
	first, err1 := strconv.Atoi(from)
	last, err2 := strconv.Atoi(to)
	if err1 != nil || err2 != nil || !reVlanRange.MatchString(v) || first < 1 || last > 4094 || first > last {
		return 0, 0, fmt.Errorf("%q is not a VLAN ID from 1 to 4094 or a range of them, such as 10-19", v)
	}
	return first, last, nil
}

func validateVlanRange(i interface{}, k string) ([]string, []error) {
	if _, _, err := parseVlanRange(i.(string)); err != nil {
		return nil, []error{fmt.Errorf("%s: %w", k, err)}
	}
	return nil, nil
}

// vlanRangesEqual is a DiffSuppressFunc for a set of VLAN IDs and ranges: two
// are the same when they hold the same IDs, however they are written.
func vlanRangesEqual(k, _, _ string, d *schema.ResourceData) bool {
	attr, _, _ := strings.Cut(k, ".")
	if !configuredAndKnown(d, attr) {
		return false
	}
	o, n := d.GetChange(attr)
	oldIDs, ok1 := vlanIDs(normalizedList(o, strings.TrimSpace))
	newIDs, ok2 := vlanIDs(normalizedList(n, strings.TrimSpace))
	return ok1 && ok2 && slices.Equal(oldIDs, newIDs)
}

// vlanIDs lists the VLAN IDs of the ranges, sorted and each once.
func vlanIDs(ranges []string) (ids []int, ok bool) {
	for _, r := range ranges {
		first, last, err := parseVlanRange(r)
		if err != nil {
			return nil, false
		}
		for id := first; id <= last; id++ {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), true
}
