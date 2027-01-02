package routeros

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var reMetadataFields = regexp.MustCompile(`^___\S+___$`)
var reTransformSet = regexp.MustCompile(`"\s*?(\S+?)\s*?\s*?:\s*?\s*?(\S+?)\s*?"`)
var reSkipFields = regexp.MustCompile(`"\s*?([^"]+?)\s*?"\s*?`)

// GetMetadata Get item metadata fields from resource schema.
func GetMetadata(s map[string]*schema.Schema) *MikrotikItemMetadata {
	meta := &MikrotikItemMetadata{}
	// Schema map iteration.
	for terraformSnakeName, terraformMetadata := range s {
		if reMetadataFields.MatchString(terraformSnakeName) {
			switch terraformSnakeName {
			case MetaId:
				meta.IdType = IdType(terraformMetadata.Default.(int))
			case MetaResourcePath:
				meta.Path = terraformMetadata.Default.(string)
			default:
				if meta.Meta == nil {
					meta.Meta = make(map[string]string)
				}
				meta.Meta[terraformSnakeName] = terraformMetadata.Default.(string)
			}
		}
	}
	return meta
}

// removedOnRouter tells whether an attribute the plan does not change is empty
// although neither the configuration nor the default is: somebody removed the
// value on the router, a read emptied the state, and ignore_changes keeps that.
// Sent, the empty value would be a new one, such as distance=0, which RouterOS
// refuses. An update of another attribute has to leave it alone. A new resource
// has nothing on the router yet.
func removedOnRouter(d *schema.ResourceData, v interface{}, schemaProp *schema.Schema, confValue cty.Value) bool {
	if d.Id() == "" || !isZeroValue(v) || !confValue.IsKnown() {
		return false
	}
	if confValue.IsNull() {
		return schemaProp.Default != nil && !isZeroValue(schemaProp.Default)
	}
	switch confValue.Type() {
	case cty.String:
		return confValue.AsString() != ""
	case cty.Number:
		return confValue.AsBigFloat().Sign() != 0
	case cty.Bool:
		return confValue.True()
	}
	return confValue.CanIterateElements() && confValue.LengthInt() > 0
}

// isEmpty tells whether an optional attribute that the plan does not change has
// nothing to send. Left out of the configuration, the value in the state is the
// router's own, such as the hold time a BGP connection takes from its template.
// Written back, it would become a setting of the item, which no longer follows
// the template. A value that the resource itself has set for the update
// (queueTypeUpdate) is sent, and a new item gets every default.
func isEmpty(propName string, schemaProp *schema.Schema, d *schema.ResourceData, confValue cty.Value) bool {
	v := d.Get(propName)
	if removedOnRouter(d, v, schemaProp, confValue) {
		return true
	}
	leftOut := func() bool {
		_, planned := d.GetChange(propName)
		return confValue.IsNull() && (isZeroValue(v) || v == planned) &&
			(schemaProp.Default == nil || d.Id() != "" && !d.IsNewResource())
	}
	switch schemaProp.Type {
	case schema.TypeString:
		return leftOut() || v.(string) == "" && schemaProp.Default == ""
	case schema.TypeFloat, schema.TypeInt:
		return leftOut() || confValue.IsNull() && schemaProp.Default == nil
	case schema.TypeBool:
		return leftOut()
	case schema.TypeList:
		if confValue.Type().ElementType().IsObjectType() {
			return len(v.([]interface{})) == 0
		}
		return confValue.IsNull()
	case schema.TypeSet:
		return confValue.IsNull()
	case schema.TypeMap:
		return len(v.(map[string]interface{})) == 0
	default:
		panic("[isEmpty] wrong resource type: " + schemaProp.Type.String())
	}
}

// noNumber is true for a number that RouterOS shows without a value: it is not set. A 0 would be one.
func noNumber(attribute *schema.Schema, value string) bool {
	return value == "" && (attribute.Type == schema.TypeInt || attribute.Type == schema.TypeFloat)
}

// loadTransformSet Converting the metadata of the 'MetaTransformSet' field into a map for forward and reverse
// transformation. This map should be applied before the logical processing of fields at the beginning of
// serialization/deserialization.
// Forward transformation for use in the 'MikrotikResourceDataToTerraform' function, reverse transformation for use
// in the 'TerraformResourceDataToMikrotik' function.
// s: "channel.config: channel","datapath.config: datapath"` in the Mikrotik (kebab) notation!
func loadTransformSet(s string, reverse bool) (m map[string]string) {
	m = make(map[string]string)
	for _, b := range reTransformSet.FindAllStringSubmatch(s, -1) {
		if !reverse {
			m[b[1]] = b[2]
		} else {
			m[b[2]] = b[1]
		}
	}
	return
}

// loadSkipFields A list of fields that will not be serialized and transferred to Mikrotik.
func loadSkipFields(s string) (m map[string]struct{}) {
	m = make(map[string]struct{})
	for _, b := range reSkipFields.FindAllStringSubmatch(s, -1) {
		m[b[1]] = struct{}{}
	}
	return
}

// ListToString Convert List and Set to a delimited string.
func ListToString(v any) (res string) {
	for i, elem := range v.([]interface{}) {
		if i > 0 {
			res += fmt.Sprintf(",%v", elem)
		} else {
			res = fmt.Sprint(elem)
		}
	}
	return
}

// removedBlocks returns the blocks (a TypeList of a resource) that the plan removes: the state has the block,
// the plan does not. TerraformResourceDataToMikrotik skips them; removedBlockUnsets unsets their fields.
func removedBlocks(s map[string]*schema.Schema, d *schema.ResourceData) (names []string) {
	for name, prop := range s {
		if _, ok := prop.Elem.(*schema.Resource); prop.Type != schema.TypeList || !ok || !d.HasChange(name) {
			continue
		}
		old, planned := d.GetChange(name)
		if o := old.([]interface{}); len(o) == 0 || o[0] == nil {
			continue
		}
		if p := planned.([]interface{}); len(p) > 0 && p[0] != nil {
			continue
		}
		names = append(names, name)
	}
	return names
}

// removedBlockUnsets returns the unset commands ("!output.filter-chain") for the fields of the removed blocks
// that current, the item as the router reports it, has. RouterOS has no command that unsets a whole block, and
// the state cannot tell a field the router reports as "false" or "" from one it does not report, nor which
// fields a RouterOS release knows, so the router's item is the list to unset. Settable fields only.
func removedBlockUnsets(s map[string]*schema.Schema, blocks []string, current MikrotikItem) MikrotikItem {
	unsets := MikrotikItem{}
	for _, name := range blocks {
		block := s[name].Elem.(*schema.Resource)
		prefix := SnakeToKebab(name) + "."
		for key := range current {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			field, ok := block.Schema[KebabToSnake(strings.TrimPrefix(key, prefix))]
			if !ok || (field.Computed && !field.Optional) {
				continue
			}
			unsets["!"+key] = ""
		}
	}
	return unsets
}

// stateValue is a value of d.Get as the plan and the state have it. During an
// apply, d.Get returns the value from before the StateFunc of the attribute.
func stateValue(attr *schema.Schema, v interface{}) interface{} {
	if attr.StateFunc == nil || v == nil {
		return v
	}
	return attr.StateFunc(v)
}

// TerraformResourceDataToMikrotik Marshal Mikrotik resource from TF resource schema.
func TerraformResourceDataToMikrotik(s map[string]*schema.Schema, d *schema.ResourceData) (MikrotikItem, *MikrotikItemMetadata) {
	item := MikrotikItem{}
	meta := &MikrotikItemMetadata{}
	rawConfig := d.GetRawConfig()
	var transformSet map[string]string
	var skipFields, setUnsetFields, revokeFields, negatedFields map[string]struct{}

	// {"channel.config: channel", "datapath.config: datapath", "schema-field-name": "mikrotik-field-name"}
	if ts, ok := s[MetaTransformSet]; ok {
		transformSet = loadTransformSet(ts.Default.(string), false)
	}

	// Resource attribute drift compensation.
	if drift := driftAttributeSlice.GetDriftMap(RouterOSVersion, s[MetaResourcePath].Default.(string), false); len(drift) > 0 {
		if transformSet == nil {
			transformSet = make(map[string]string)
		}
		for k, v := range drift {
			transformSet[k] = v
		}
	}

	// "field_first", "field_second", "field_third"
	if sf, ok := s[MetaSkipFields]; ok {
		skipFields = loadSkipFields(sf.Default.(string))
	}
	if suf, ok := s[MetaSetUnsetFields]; ok {
		setUnsetFields = loadSkipFields(suf.Default.(string))
	}
	if rf, ok := s[MetaRevokeFields]; ok {
		revokeFields = loadSkipFields(rf.Default.(string))
	}
	if nf, ok := s[MetaNegatedFields]; ok {
		negatedFields = loadSkipFields(nf.Default.(string))
	}

	newerAttributes := minVersionAttributes[s[MetaResourcePath].Default.(string)]
	quietLists := generatedQuietLists[s[MetaResourcePath].Default.(string)]

	// Schema map iteration.
	for terraformSnakeName, terraformMetadata := range s {
		// Fill in the metadata fields.
		if reMetadataFields.MatchString(terraformSnakeName) {
			switch terraformSnakeName {
			case MetaId:
				meta.IdType = IdType(terraformMetadata.Default.(int))
			case MetaResourcePath:
				meta.Path = terraformMetadata.Default.(string)
			case MetaTransformSet, MetaSkipFields, MetaSetUnsetFields, MetaDropByValue, MetaRevokeFields,
				MetaNegatedFields:
				continue
			default:
				meta.Meta[terraformSnakeName] = terraformMetadata.Default.(string)
			}
			continue
		}

		// Skip the fields specified in the schema.
		if _, ok := skipFields[terraformSnakeName]; ok {
			continue
		}

		// Skip all read-only properties.
		if terraformMetadata.Computed && !terraformMetadata.Optional {
			continue
		}

		if min, ok := newerAttributes[terraformSnakeName]; ok && skipNewerAttribute(d, terraformSnakeName, min) {
			continue
		}

		// A secret that has to be there is missing where its write-only twin has not changed: the router has it.
		if terraformMetadata.Required && rawConfig.Type().IsObjectType() && rawConfig.IsKnown() && !rawConfig.IsNull() &&
			rawConfig.Type().HasAttribute(terraformSnakeName) && rawConfig.GetAttr(terraformSnakeName).IsNull() {
			continue
		}

		/*
			Skip all empty Optional fields.
			This logic may be broken, but I don't have enough examples to test it.

			All fields checked in Winbox must be Optional: true & Computed: true.
			Otherwise, there will be an error: "After applying this test step, the plan was not empty."

			        Terraform will perform the following actions:

			          # routeros_interface_bridge.test_bridge will be updated in-place
			          ~ resource "routeros_interface_bridge" "test_bridge" {
			              - fast_forward        = true -> null
			                id                  = "*DD"
			                name                = "test_bridge"
			                # (22 unchanged attributes hidden)
			            }
		*/
		/*
			old, new := d.GetChange(terraformSnakeName)
			conf := d.GetRawConfig().GetAttr(terraformSnakeName).IsNull()
			fmt.Println(rawConfig.GetAttr(terraformSnakeName).IsKnown())
			fmt.Printf("%25s - old: '%10v', new: '%10v', isNull: %v", terraformSnakeName, old, new, conf)
		*/
		removed := false
		if _, block := terraformMetadata.Elem.(*schema.Resource); !block && terraformMetadata.Optional &&
			!terraformMetadata.Computed && terraformMetadata.Default == nil {
			removed = removedFromConfig(d, terraformSnakeName)
		}
		if terraformMetadata.Optional && !removed && !d.HasChange(terraformSnakeName) &&
			isEmpty(terraformSnakeName, s[terraformSnakeName], d, rawConfig.GetAttr(terraformSnakeName)) {
			if field, ok := noByDefault(s, d, terraformSnakeName); ok {
				item[field] = "no"
			}
			// fmt.Println(" ... skipped")
			continue
		}
		// fmt.Println()

		// terraformSnakeName = fast_forward, schemaPropData = true
		// NewMikrotikItem.Fields["fast-forward"] = "true"
		mikrotikKebabName := SnakeToKebab(terraformSnakeName)
		value := stateValue(terraformMetadata, d.Get(terraformSnakeName))
		if leaveHidden(d, terraformMetadata, terraformSnakeName, value, rawConfig) {
			continue
		}

		// WiFi basic_rates_ag -> basic-rates-a/g
		if transformSet != nil && terraformMetadata.Type != schema.TypeMap {
			if new, ok := transformSet[terraformSnakeName]; ok {
				mikrotikKebabName = SnakeToKebab(new)
			}
		}

		if removed && isZeroValue(value) { // Otherwise the update of the resource has a value for it.
			// One that cannot be cleared stays: leftOutServer has told why, or that it was never configured.
			// Any other without a rule is one whose removal the plan mostly hides: it is sent as empty.
			c := clearingOf(s, terraformSnakeName, d.GetRawPlan())
			if c.key != "" {
				item[c.key] = c.value
			}
			if c.refused == "" || slices.Contains(shownWhenLeftOut(s), terraformSnakeName) {
				continue
			}
		}

		if d.Id() == "" && emptyList(value) && slices.Contains(quietLists, mikrotikKebabName) {
			continue
		}

		switch terraformMetadata.Type {
		case schema.TypeString:
			if _, ok := setUnsetFields[terraformSnakeName]; ok && value.(string) == "" {
				// Unset
				item["!"+mikrotikKebabName] = ""
				continue
			}
			item[mikrotikKebabName] = value.(string)
		case schema.TypeFloat:
			item[mikrotikKebabName] = strconv.FormatFloat(value.(float64), 'f', -1, 64)
		case schema.TypeInt:
			// Removed from the configuration: d.Get cannot tell that from a configured 0.
			if _, ok := setUnsetFields[terraformSnakeName]; ok && terraformMetadata.Default == nil &&
				rawConfig.GetAttr(terraformSnakeName).IsNull() {
				item["!"+mikrotikKebabName] = ""
				continue
			}
			item[mikrotikKebabName] = strconv.Itoa(value.(int))
		case schema.TypeBool:
			// true:  {...,"interfaces":"ether3","passive":"","priority":"128",...}
			// false: {...,"interfaces":"ether3",             "priority":"128",...}
			if _, ok := setUnsetFields[terraformSnakeName]; ok {
				if value.(bool) {
					item[mikrotikKebabName] = ""
				} else {
					// Unset
					item["!"+mikrotikKebabName] = ""
				}
				continue
			}
			item[mikrotikKebabName] = BoolToMikrotikJSON(value.(bool))
		// Used to represent an ordered collection of items.
		case schema.TypeList:

			switch terraformMetadata.Elem.(type) {
			case *schema.Schema:
				if _, ok := setUnsetFields[terraformSnakeName]; ok && len(value.([]interface{})) == 0 {
					// Unset, as for a string: an empty list sends !name, not name="".
					item["!"+mikrotikKebabName] = ""
					continue
				}
				if _, ok := negatedFields[terraformSnakeName]; ok {
					item[mikrotikKebabName] = joinNegatable(value.([]interface{}))
					continue
				}
				item[mikrotikKebabName] = ListToString(value)

			case *schema.Resource:

				// Skip an empty or omitted block: the planned value can be an empty list (the block was
				// removed from the configuration, see removedBlocks), and the configuration can be null,
				// unknown or empty while the state keeps the block (lifecycle.ignore_changes, or a block read
				// from the router that the configuration never set). Indexing [0] panicked in these cases.
				nested := value.([]interface{})
				if len(nested) == 0 || nested[0] == nil {
					continue
				}
				cfg := rawConfig.GetAttr(terraformSnakeName)
				if cfg.IsNull() || !cfg.IsKnown() || cfg.LengthInt() == 0 {
					continue
				}

				list := nested[0].(map[string]interface{})
				ctyList := cfg.AsValueSlice()[0]

				for fieldName, value := range list {
					// "output.0.affinity"
					fieldNameInState := fmt.Sprintf("%v.%v.%v", terraformSnakeName, 0, fieldName)
					fieldSchema := terraformMetadata.Elem.(*schema.Resource).Schema[fieldName]

					// Skip all read-only properties.
					if fieldSchema.Computed && !fieldSchema.Optional {
						continue
					}

					if fieldSchema.Optional && !d.HasChange(fieldNameInState) &&
						isEmpty(fieldNameInState, fieldSchema, d, ctyList.GetAttr(fieldName)) {
						continue
					}
					fieldName = SnakeToKebab(mikrotikKebabName + "." + fieldName)

					// Serialization of sets and lists.
					switch fieldSchema.Type {
					case schema.TypeSet:
						value = ListToString(value.(*schema.Set).List())
					case schema.TypeList:
						value = ListToString(value)
					}

					switch value := value.(type) {
					case string:
						item[fieldName] = value
					case int:
						item[fieldName] = strconv.Itoa(value)
					case bool:
						item[fieldName] = BoolToMikrotikJSON(value)
					}
				}
			}
			// Used to represent an unordered collection of items.
		case schema.TypeSet:
			if _, ok := setUnsetFields[terraformSnakeName]; ok && value.(*schema.Set).Len() == 0 {
				// Unset, as for a list.
				item["!"+mikrotikKebabName] = ""
				continue
			}
			if _, ok := revokeFields[terraformSnakeName]; ok {
				// policy = ["api", "read", "winbox"] -> ["api", "read"]
				// old = ... read, !telnet, !rommon, api, !local, winbox
				// new = api, read
				var res []string
				for _, v := range d.GetRawConfig().GetAttr(terraformSnakeName).AsValueSet().Values() {
					res = append(res, v.AsString())
				}

				old, _ := d.GetChange(terraformSnakeName)
				for _, v := range old.(*schema.Set).List() {
					elem := v.(string)
					if len(elem) > 0 && elem[0] != '!' && !slices.Contains(res, elem) {
						res = append(res, "!"+elem)
					}
				}
				item[mikrotikKebabName] = strings.Join(res, ",")
				continue
			}
			if _, ok := negatedFields[terraformSnakeName]; ok {
				item[mikrotikKebabName] = joinNegatable(value.(*schema.Set).List())
				continue
			}
			item[mikrotikKebabName] = ListToString(value.(*schema.Set).List())
		case schema.TypeMap:
			// Only send the keys the user configured. Keys read back from the router (inherited or
			// default values) are kept in state and hidden from the diff by AlwaysPresentNotUserProvided;
			// writing them back would pin stale copies as inline settings on the device.
			configured, filter := configuredMapKeys(rawConfig, terraformSnakeName)
			for k, v := range value.(map[string]interface{}) {
				if _, ok := configured[k]; filter && !ok || terraformMetadata.Sensitive && v == hiddenSecret {
					continue
				}
				// channel + "." + config
				k = SnakeToKebab(mikrotikKebabName + "." + k)
				// Field transformation: "channel.config" ---> "channel".
				if transformSet != nil {
					if new, ok := transformSet[k]; ok {
						k = new
					}
				}

				// Conversion of boolean values.
				s := BoolToMikrotikJSONStr(v.(string))

				item[k] = s
			}
		default:
			panic(fmt.Sprintf("[TerraformResourceDataToMikrotik] resource type not implemented: %v for '%v'",
				terraformMetadata.Type, terraformSnakeName))
		}

	}

	compatWriteFields(item, meta.Path, d)
	return item, meta
}

// configuredMapKeys returns the keys the user set for the map attribute name in the raw configuration.
// filter is false when the configuration is unavailable or not yet known, in which case the caller
// should fall back to sending the whole map.
func configuredMapKeys(rawConfig cty.Value, name string) (keys map[string]struct{}, filter bool) {
	if rawConfig.IsNull() || !rawConfig.IsKnown() || !rawConfig.Type().IsObjectType() ||
		!rawConfig.Type().HasAttribute(name) {
		return nil, false
	}

	attr := rawConfig.GetAttr(name)
	if attr.IsNull() {
		// The attribute is not configured at all: nothing to send.
		return map[string]struct{}{}, true
	}
	if !attr.IsKnown() || !(attr.Type().IsMapType() || attr.Type().IsObjectType()) {
		return nil, false
	}

	keys = make(map[string]struct{})
	for it := attr.ElementIterator(); it.Next(); {
		k, _ := it.Element()
		keys[k.AsString()] = struct{}{}
	}
	return keys, true
}

// MikrotikResourceDataToTerraform Unmarshal Mikrotik resource (incoming data: JSON, etc.) to TF resource schema.
func MikrotikResourceDataToTerraform(item MikrotikItem, s map[string]*schema.Schema, d *schema.ResourceData) diag.Diagnostics {
	item = compatReadFields(item, s[MetaResourcePath].Default.(string), d)
	var diags diag.Diagnostics
	var err error
	var transformSet map[string]string
	var setUnsetFields, skipFields, dropByValue map[string]struct{}

	// {"channel": "channel.config", "mikrotik-field-name": "schema-field-name"}
	if ts, ok := s[MetaTransformSet]; ok {
		transformSet = loadTransformSet(ts.Default.(string), true)
	}

	// Resource attribute drift compensation.
	if drift := driftAttributeSlice.GetDriftMap(RouterOSVersion, s[MetaResourcePath].Default.(string), true); len(drift) > 0 {
		if transformSet == nil {
			transformSet = make(map[string]string)
		}
		for k, v := range drift {
			transformSet[k] = v
		}
	}

	// "field_first", "field_second", "field_third"
	if suf, ok := s[MetaSetUnsetFields]; ok {
		setUnsetFields = loadSkipFields(suf.Default.(string))
	}
	if sf, ok := s[MetaSkipFields]; ok {
		skipFields = loadSkipFields(sf.Default.(string))
	}

	negatedFields := map[string]struct{}{}
	if nf, ok := s[MetaNegatedFields]; ok {
		negatedFields = loadSkipFields(nf.Default.(string))
	}

	if dbv, ok := s[MetaDropByValue]; ok {
		dropByValue = loadSkipFields(dbv.Default.(string))
	}

	// TypeMap,TypeSet initialization information storage.
	var maps = make(map[string]map[string]interface{})
	var nestedLists = make(map[string]map[string]interface{})
	// The attributes in the reply, also those whose value is dropped.
	var reported = make(map[string]struct{})

	// Incoming map iteration.
	for mikrotikKebabName, mikrotikValue := range item {
		// Set the ID.
		//if mikrotikKebabName == ".id" {
		//	if err = d.Set(KeyId, mikrotikValue); err != nil {
		//		diags = append(diags, diag.FromErr(err)...)
		//	}
		//	continue
		//}

		// Skip all service fields (i.e. `.id`, `.nextid`, `ret` ...).
		if mikrotikKebabName[0:1] == "." || mikrotikKebabName == "ret" {
			continue
		}

		// Mikrotik fields transformation: "channel" ---> "channel.config".
		// For further use in the map.
		if transformSet != nil {
			if new, ok := transformSet[mikrotikKebabName]; ok {
				mikrotikKebabName = new
			}
		}

		// No argument has a space in its name. /iot/mqtt/brokers has "Will message enabled" (7.24.8, 7.25.3 and 7.26rc4).
		if strings.Contains(mikrotikKebabName, " ") {
			continue
		}

		// field-name => field_name
		terraformSnakeName := KebabToSnake(mikrotikKebabName)

		attribute, _, _ := strings.Cut(terraformSnakeName, ".")
		reported[attribute] = struct{}{}

		if _, ok := dropByValue[mikrotikValue]; ok {
			continue
		}

		if skipFields != nil {
			// A required one picks the item, such as the name of a port of a switch, and is not sent. An import has
			// no value for it yet. Later the one of the configuration stays.
			_, skipped := skipFields[terraformSnakeName]
			if a := s[terraformSnakeName]; skipped && (a == nil || !a.Required || d.Get(terraformSnakeName) != "") {
				continue
			}
		}

		// Composite fields.
		var subFieldSnakeName string
		if strings.Contains(terraformSnakeName, ".") {
			f := strings.SplitN(terraformSnakeName, ".", 2)
			terraformSnakeName, subFieldSnakeName = f[0], f[1]
		}

		if _, ok := s[terraformSnakeName]; !ok {
			// For development.
			// panic("[MikrotikResourceDataToTerraform] The field was lost during the Schema development: " + terraformSnakeName)
			diags = append(diags, diag.Diagnostic{
				Severity: lostFieldSeverity(),
				Summary:  "Field '" + terraformSnakeName + "' not found in the schema",
				Detail: fmt.Sprintf("[MikrotikResourceDataToTerraform] The field was lost during the Schema development: ▷ '%s': '%s' ◁",
					terraformSnakeName, maskValue(s[MetaResourcePath].Default.(string), mikrotikKebabName, mikrotikValue)),
			})
			// Catch all fields.
			continue
		}

		if noNumber(s[terraformSnakeName], mikrotikValue) {
			if err = d.Set(terraformSnakeName, nil); err != nil {
				diags = append(diags, diag.FromErr(err)...)
			}
			continue
		}

		switch s[terraformSnakeName].Type {
		case schema.TypeString:
			err = d.Set(terraformSnakeName, mikrotikValue)

		case schema.TypeFloat:
			f, e := strconv.ParseFloat(mikrotikValue, 64)
			if e != nil {
				diags = diag.Errorf("%v for '%v' field", e, terraformSnakeName)
				break
			}
			err = d.Set(terraformSnakeName, f)

		case schema.TypeInt:
			i, e := strconv.Atoi(mikrotikValue)
			if e != nil {
				diags = diag.Errorf("%v for '%v' field", e, terraformSnakeName)
				break
			}
			err = d.Set(terraformSnakeName, i)

		case schema.TypeBool:
			if _, ok := setUnsetFields[terraformSnakeName]; ok {
				err = d.Set(terraformSnakeName, true)
				break
			}
			err = d.Set(terraformSnakeName, BoolFromMikrotikJSON(mikrotikValue))

		case schema.TypeList, schema.TypeSet:
			var l []interface{}

			// Don't fill in empty strings (preventing a non-empty plan).
			// |   # routeros_interface_wireguard_peer.wg_peer will be updated in-place
			// |   ~ resource "routeros_interface_wireguard_peer" "wg_peer" {
			// |       ~ allowed_address       = [
			// |           - "",
			// |         ]
			// |         id                    = "*2"
			// |         # (7 unchanged attributes hidden)
			// |     }

			// Flat Lists & Sets:
			if _, ok := s[terraformSnakeName].Elem.(*schema.Schema); mikrotikValue != "" && ok {
				values := strings.Split(mikrotikValue, ",")
				if _, ok := negatedFields[terraformSnakeName]; ok {
					values = splitNegatable(mikrotikValue)
				}
				for _, v := range values {
					switch s[terraformSnakeName].Elem.(*schema.Schema).Type {
					case schema.TypeFloat:
						f, err := strconv.ParseFloat(v, 64)
						if err != nil {
							diags = diag.Errorf("%v for '%v' field", err, terraformSnakeName)
							continue
						}
						l = append(l, f)

					case schema.TypeInt:
						i, err := strconv.Atoi(v)
						if err != nil {
							diags = diag.Errorf("%v for '%v' field", err, terraformSnakeName)
							continue
						}
						l = append(l, i)

					default:
						l = append(l, v)
					}
				}

				if err != nil {
					break // case
				}
			}

			if s[terraformSnakeName].Type == schema.TypeList {
				switch s[terraformSnakeName].Elem.(type) {
				case *schema.Schema:
					err = d.Set(terraformSnakeName, l)
				case *schema.Resource:
					var v any

					if _, ok := s[terraformSnakeName].Elem.(*schema.Resource).Schema[subFieldSnakeName]; !ok {
						diags = append(diags, diag.Diagnostic{
							Severity: diag.Warning,
							Summary:  "Field '" + terraformSnakeName + "." + subFieldSnakeName + "' not found in the schema",
							Detail: fmt.Sprintf("[MikrotikResourceDataToTerraform] the datasource Schema sub-field was lost during development: ▷ '%s.%s' ◁",
								terraformSnakeName, subFieldSnakeName),
						})
						continue
					}

					if noNumber(s[terraformSnakeName].Elem.(*schema.Resource).Schema[subFieldSnakeName], mikrotikValue) {
						continue
					}

					switch s[terraformSnakeName].Elem.(*schema.Resource).Schema[subFieldSnakeName].Type {
					case schema.TypeString:
						v = mikrotikValue
					case schema.TypeFloat:
						v, err = strconv.ParseFloat(mikrotikValue, 64)
						if err != nil {
							diags = diag.Errorf("%v for '%v.%v' field", err, terraformSnakeName, subFieldSnakeName)
						}
					case schema.TypeInt:
						v, err = strconv.Atoi(mikrotikValue)
						if err != nil {
							diags = diag.Errorf("%v for '%v.%v' field", err, terraformSnakeName, subFieldSnakeName)
						}
					case schema.TypeBool:
						v = BoolFromMikrotikJSON(mikrotikValue)
					case schema.TypeSet, schema.TypeList:
						var nl []interface{} // Nested list.
						var values []string  // An empty value has no elements, as for a flat list.
						if mikrotikValue != "" {
							values = strings.Split(mikrotikValue, ",")
						}

						for _, v := range values {
							switch s[terraformSnakeName].Elem.(*schema.Resource).Schema[subFieldSnakeName].Elem.(*schema.Schema).Type {
							case schema.TypeFloat:
								f, err := strconv.ParseFloat(v, 64)
								if err != nil {
									diags = diag.Errorf("%v for '%v' field", err, terraformSnakeName)
									continue
								}
								nl = append(nl, f)

							case schema.TypeInt:
								i, err := strconv.Atoi(v)
								if err != nil {
									diags = diag.Errorf("%v for '%v' field", err, terraformSnakeName)
									continue
								}
								nl = append(nl, i)

							default:
								nl = append(nl, v)
							}
						}

						v = nl
					}

					if err != nil {
						break
					}

					if list, ok := nestedLists[terraformSnakeName]; !ok {
						nestedLists[terraformSnakeName] = map[string]interface{}{subFieldSnakeName: v}
					} else {
						list[subFieldSnakeName] = v
					}
				}
			} else {
				err = d.Set(terraformSnakeName,
					schema.NewSet(schema.HashSchema(s[terraformSnakeName].Elem.(*schema.Schema)), l))
			}

		case schema.TypeMap:
			// "yes" -> "true"; "no" -> "false"
			mikrotikValue = BoolFromMikrotikJSONStr(mikrotikValue)

			if m, ok := maps[terraformSnakeName]; !ok {
				// Create a new map when processing the first incoming field.
				maps[terraformSnakeName] = map[string]interface{}{subFieldSnakeName: mikrotikValue}
			} else {
				m[subFieldSnakeName] = mikrotikValue
			}

		default:
			// For development.
			//panic(fmt.Sprintf("[MikrotikResourceDataToTerraform] resource type not implemented: %v for '%v'",
			//	s[terraformSnakeName].Type.String(), mikrotikValue))
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Can't fill the schema field",
				Detail: fmt.Sprintf("Resource type not implemented: '%v' for '%v'",
					s[terraformSnakeName].Type.String(), terraformSnakeName),
			})
		}

		if err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	// Lists processing.
	for name, list := range nestedLists {
		if err = d.Set(name, []interface{}{list}); err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	}
	// Maps processing.
	for name, m := range maps {
		if err = d.Set(name, m); err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	}

	// A whole item has its ID. The API's set returns nothing, and the settings of a menu have no ID.
	if item[Id.String()] != "" {
		diags = append(diags, clearUnsetFields(s, d, reported)...)
	}

	return diags
}

func MikrotikResourceDataToTerraformDatasource(items *[]MikrotikItem, resourceDataKeyName string, s map[string]*schema.Schema, d *schema.ResourceData) diag.Diagnostics {
	var diags diag.Diagnostics
	var dsItems []map[string]interface{}
	// System resource have an empty 'resourceDataKeyName'.
	var isSystemDatasource bool = (resourceDataKeyName == "")
	var transformSet map[string]string
	var skipFields map[string]struct{}

	var path = s[MetaResourcePath].Default.(string)

	// Resource attribute drift compensation.
	if drift := driftAttributeSlice.GetDriftMap(RouterOSVersion, path, true); len(drift) > 0 {
		if transformSet == nil {
			transformSet = make(map[string]string)
		}
		for k, v := range drift {
			transformSet[k] = v
		}
	}

	if sf, ok := s[MetaSkipFields]; ok {
		skipFields = loadSkipFields(sf.Default.(string))
	}

	// Checking the schema.
	if !isSystemDatasource {
		sv, ok := s[resourceDataKeyName]
		if !ok {
			// For development.
			//panic("[MikrotikResourceDataToTerraformDatasource] the datasource Schema field was lost during development: " + resourceDataKeyName)
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Field '" + resourceDataKeyName + "' not found in the schema",
				Detail: fmt.Sprintf("[MikrotikResourceDataToTerraformDatasource] the datasource Schema field was lost during development: ▷ '%s' ◁",
					resourceDataKeyName),
			})
			// Or panic.
			return diags
		}
		s = sv.Elem.(*schema.Resource).Schema
	}

	if isSystemDatasource && len(*items) != 1 {
		diags = append(diags, diag.Diagnostic{
			Severity: diag.Error,
			Summary:  "System resources should not return an array of values",
			Detail: fmt.Sprintf("[MikrotikResourceDataToTerraformDatasource] system resource '%s' polling returned %d values",
				s[MetaResourcePath].Default.(string), len(*items)),
		})
		return diags
	}

	// Array of Mikrotik items iteration.
	for _, item := range *items {

		dsItem := map[string]interface{}{}

		// Incoming map iteration.
		for mikrotikKebabName, mikrotikValue := range item {
			// MT can return the field name in uppercase format.
			mikrotikKebabName = strings.ToLower(mikrotikKebabName)
			// In this case the ID must be a string.
			if mikrotikKebabName == ".id" {
				dsItem["id"] = mikrotikValue
				continue
			}

			// Skip all service fields.
			if mikrotikKebabName[0:1] == "." {
				continue
			}

			// Mikrotik fields transformation: "channel" ---> "channel.config".
			// For further use in the map.
			if transformSet != nil {
				if new, ok := transformSet[mikrotikKebabName]; ok {
					mikrotikKebabName = new
				}
			}

			// field-name => field_name
			terraformSnakeName := KebabToSnake(mikrotikKebabName)

			if skipFields != nil {
				if _, ok := skipFields[terraformSnakeName]; ok {
					continue
				}
			}

			if _, ok := s[terraformSnakeName]; !ok {
				// For development.
				//panic("[MikrotikResourceDataToTerraformDatasource] the field was lost during development.: " + terraformSnakeName)
				diags = append(diags, diag.Diagnostic{
					Severity: lostFieldSeverity(),
					Summary:  "Field '" + terraformSnakeName + "' not found in the schema",
					Detail: fmt.Sprintf("[MikrotikResourceDataToTerraformDatasource] the field was lost during the Schema development: ▷ '%s': '%s' ◁",
						terraformSnakeName, maskValue(path, mikrotikKebabName, mikrotikValue)),
				})
				// Catch all fields.
				continue
			}

			if noNumber(s[terraformSnakeName], mikrotikValue) {
				continue
			}

			var propValue interface{}

			switch s[terraformSnakeName].Type {
			case schema.TypeString:
				propValue = mikrotikValue

			case schema.TypeFloat:
				f, err := strconv.ParseFloat(mikrotikValue, 64)
				if err != nil {
					diags = append(diags, diag.Errorf("%v for '%v' field", err, terraformSnakeName)...)
					continue
				}
				propValue = f

			case schema.TypeInt:
				i, err := strconv.Atoi(mikrotikValue)
				if err != nil {
					diags = append(diags, diag.Errorf("%v for '%v' field", err, terraformSnakeName)...)
					continue
				}
				propValue = i

			case schema.TypeBool:
				// TODO Add support for set/unset fields?
				propValue = BoolFromMikrotikJSON(mikrotikValue)

			case schema.TypeList:
				var l []interface{}
				if mikrotikValue != "" {
					for _, s := range strings.Split(mikrotikValue, ",") {
						l = append(l, s)
					}
				}
				propValue = l

			// TODO Add processing of missing types: List(int), Set, Map
			case schema.TypeSet:
				var l []interface{}
				if mikrotikValue != "" {
					for _, s := range strings.Split(mikrotikValue, ",") {
						l = append(l, s)
					}
				}
				// String sets only (schema.HashString)!
				propValue = schema.NewSet(schema.HashString, l)

			default:
				// For development.
				//panic(fmt.Sprintf("Resource type not implemented: %v for '%v'",
				//	s[terraformSnakeName].Type.String(), mikrotikValue))
				diags = append(diags, diag.Diagnostic{
					Severity: diag.Warning,
					Summary:  "Can't fill the schema field",
					Detail: fmt.Sprintf("Resource type not implemented: %v for '%v'",
						s[terraformSnakeName].Type.String(), mikrotikValue),
				})

			}

			dsItem[terraformSnakeName] = propValue
		}

		dsItems = append(dsItems, dsItem)
	}

	d.SetId(UniqueId())
	if !isSystemDatasource {
		if err := d.Set(resourceDataKeyName, dsItems); err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	} else {
		for k, v := range dsItems[0] {
			if err := d.Set(k, v); err != nil {
				diags = append(diags, diag.FromErr(err)...)
			}
		}
	}

	return diags
}

// Copied from terraform-plugin-testing@v1.2.0/helper/resource/id.go
// Because this functionality is marked deprecated.
const UniqueIdPrefix = `terraform-`

// idCounter is a monotonic counter for generating ordered unique ids.
var idMutex sync.Mutex
var idCounter uint32

func UniqueId() string {
	return PrefixedUniqueId(UniqueIdPrefix)
}

func PrefixedUniqueId(prefix string) string {
	// Be precise to 4 digits of fractional seconds, but remove the dot before the
	// fractional seconds.
	timestamp := strings.Replace(
		time.Now().UTC().Format("20060102150405.0000"), ".", "", 1)

	idMutex.Lock()
	defer idMutex.Unlock()
	idCounter++
	return fmt.Sprintf("%s%s%08x", prefix, timestamp, idCounter)
}

// lostFieldSeverity is the severity of "field not found in the schema": a
// warning for users, an error with ROS_STRICT_SCHEMA set (the test runs), so
// that a field RouterOS added and the schema lacks fails the tests.
func lostFieldSeverity() diag.Severity {
	if os.Getenv("ROS_STRICT_SCHEMA") != "" {
		return diag.Error
	}
	return diag.Warning
}

// emptyList tells whether a value is a list or a set without entries. A new item of a generated resource goes without it:
// RouterOS refuses name="" for some lists, and keeps an empty matcher for others.
func emptyList(value any) bool {
	switch v := value.(type) {
	case []any:
		return len(v) == 0
	case *schema.Set:
		return v.Len() == 0
	}
	return false
}
