package routeros

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// virtualDisks are the kinds of /disk that somebody adds and that write over no physical disk.
var virtualDisks = []string{"tmpfs", "ramdisk", "file", "nfs", "smb", "sshfs", "iscsi", "nvme-tcp"}

// diskArguments are the attributes that belong to one kind of disk. RouterOS takes them for another kind, too, and does
// not show them then.
var diskArguments = map[string][]string{
	"tmpfs":    {"tmpfs_max_size"},
	"ramdisk":  {"ramdisk_size"},
	"file":     {"file_offset", "file_path", "file_size"},
	"nfs":      {"nfs_address", "nfs_share"},
	"smb":      {"smb_address", "smb_encryption", "smb_password", "smb_share", "smb_user"},
	"sshfs":    {"sshfs_address", "sshfs_password", "sshfs_path", "sshfs_port", "sshfs_user"},
	"iscsi":    {"iscsi_address", "iscsi_iqn", "iscsi_port"},
	"nvme-tcp": {"nvme_tcp_address", "nvme_tcp_host_name", "nvme_tcp_nqn", "nvme_tcp_password", "nvme_tcp_port"},
}

// diskShares are the attributes for other machines, and the one without which RouterOS does not show them.
var diskShares = map[string][]string{
	"iscsi_export":    {"iscsi_server_iqn", "iscsi_server_port"},
	"nvme_tcp_export": {"nvme_tcp_server_allow_host_name", "nvme_tcp_server_nqn", "nvme_tcp_server_password", "nvme_tcp_server_port"},
	"smb_sharing":     {"smb_server_encryption", "smb_server_password", "smb_server_user"},
}

func diskDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	config := d.GetRawConfig()
	if config.IsNull() || !config.IsKnown() {
		return nil
	}
	kind := config.GetAttr("type")
	if kind.IsNull() || !kind.IsKnown() {
		return nil
	}
	// One that only the apply knows can be null then: Terraform asks again with its value.
	set := func(attribute string) bool { v := config.GetAttr(attribute); return v.IsKnown() && !v.IsNull() }
	missing := func(attribute string) bool { return config.GetAttr(attribute).IsNull() }
	off := func(attribute string) bool {
		v := config.GetAttr(attribute)
		return v.IsNull() || v.IsKnown() && v.False()
	}
	// One that had a path and loses it gets the error for an attribute that cannot be removed.
	if had, _ := d.GetChange("file_path"); kind.AsString() == "file" && missing("file_path") && had == "" {
		return fmt.Errorf("a disk with type = \"file\" needs file_path")
	}
	return checkDisk(kind.AsString(), set, missing, off)
}

// checkDisk says what is wrong with the attributes that the configuration sets for this kind of disk. One whose value is not
// known yet is neither set nor missing.
func checkDisk(kind string, set, missing, off func(attribute string) bool) error {
	for _, other := range virtualDisks {
		if other == kind {
			continue
		}
		for _, attribute := range diskArguments[other] {
			if set(attribute) {
				return fmt.Errorf("%s is only for a disk with type = %q, and this one has type = %q", attribute, other, kind)
			}
		}
	}
	for _, share := range []string{"iscsi_export", "nvme_tcp_export", "smb_sharing"} {
		for _, attribute := range diskShares[share] {
			if set(attribute) && off(share) {
				return fmt.Errorf("%s needs %s = true", attribute, share)
			}
		}
	}
	if set("nvme_tcp_server_password") && missing("nvme_tcp_server_allow_host_name") {
		return fmt.Errorf("nvme_tcp_server_password needs nvme_tcp_server_allow_host_name")
	}
	return nil
}

// sizeOfOtherFile asks for the size of the file when the disk gets another one and the configuration has no size. Without
// that RouterOS gives the file the size of the one before, and cuts off the end of a larger file.
func sizeOfOtherFile(do func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		config := d.GetRawConfig()
		if d.HasChange("file_path") && !config.IsNull() && config.GetAttr("file_size").IsNull() {
			if err := d.Set("file_size", "auto"); err != nil {
				return diag.FromErr(err)
			}
		}
		return do(ctx, d, m)
	}
}

// onlyVirtualDisk asks the router for the kind of the disk before it does something with it, and refuses a physical disk, a
// partition, an array and an encrypted disk. An import can bring one in.
func onlyVirtualDisk(s map[string]*schema.Schema, do func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata := GetMetadata(s)
		id, err := dynamicIdLookup(metadata.IdType, metadata.Path, m.(Client), d)
		if err == errorNoLongerExists {
			return do(ctx, d, m)
		}
		if err != nil {
			return diag.FromErr(err)
		}
		disks, err := ReadItems(&ItemId{Id, id}, metadata.Path, m.(Client))
		if err != nil {
			return diag.FromErr(err)
		}
		for _, disk := range *disks {
			if !slices.Contains(virtualDisks, disk["type"]) {
				return diag.Errorf("the disk %q has type = %q on the router, and this resource changes and removes only %s. "+
					"To take it out of the state and leave it as it is: terraform state rm",
					disk["slot"], disk["type"], strings.Join(virtualDisks, ", "))
			}
		}
		return do(ctx, d, m)
	}
}
