package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// resource path is '/interface/vlan' etc.
// resource query is '/id' or '?.id=*39'.
var (
	errEmptyId   = fmt.Errorf("the resource id not defined")
	errEmptyItem = fmt.Errorf("the item is null")
	errEmptyPath = fmt.Errorf("the resource path not defined")
)

// https://help.mikrotik.com/docs/display/ROS/REST+API

func CreateItem(ctx context.Context, item MikrotikItem, resourcePath string, c Client) (MikrotikItem, error) {
	if item == nil {
		return nil, errEmptyItem
	}
	if resourcePath == "" {
		return nil, errEmptyPath
	}

	var crud = crudCreate

	if cm := ctxGetCrudMethod(ctx); cm != crudUnknown {
		crud = cm
		if c.GetTransport() == TransportREST {
			// apiMethodName[crud] is CLI path
			resourcePath += apiMethodName[crud]
		}
	}

	res := MikrotikItem{}
	err := c.SendRequest(crud, &URL{Path: resourcePath}, item, &res)

	return res, err
}

func ReadItems(id *ItemId, resourcePath string, c Client) (*[]MikrotikItem, error) {
	// id can be empty.

	if resourcePath == "" {
		return nil, errEmptyPath
	}

	url := &URL{Path: resourcePath}

	// If the 'id' is nil, then this is a Datasource reading (resource Path only).
	if id != nil {
		// REST: prevent 404 'Not Found' error by direct resource request (/interface/vlan/*39).
		// Error occurs when a resource has been deleted outside terraform control.
		// But in the case below we have an empty [] or non-empty array [{...}].

		// /interface/vlan?.id=*39
		url.Query = []string{"?" + id.Type.String() + "=" + id.Value}
	}

	var res []MikrotikItem
	err := c.SendRequest(crudRead, url, nil, &res)
	if err == nil && id != nil {
		err = checkFoundItems(res, resourcePath, id.Type.String(), id.Value)
	}
	if err != nil {
		return &[]MikrotikItem{}, err
	}

	return &res, nil
}

// checkFoundItems returns an error if an item found by its id, name or comment
// has none of the values asked for. The caller may put the id of the item into the state, and
// a later destroy would then remove an item Terraform does not manage.
//
// RouterOS compares these three as text, with the case. Other fields it parses, and an item
// it found rightly can show another value than the one asked for (1m30s for
// 90s, false for no), so they are not checked.
func checkFoundItems(items []MikrotikItem, resourcePath, field string, values ...string) error {
	switch field {
	case Id.String(), Name.String(), "comment":
	default:
		return nil
	}

	for _, item := range items {
		// RouterOS leaves out a comment that is not set. An item without an id or a name is the settings of
		// a menu (/ip/dns), which RouterOS returns whatever the query.
		got, ok := item[field]
		if !ok && field != "comment" {
			continue
		}
		if !slices.Contains(values, got) {
			masked := make([]string, len(values))
			for i, value := range values {
				masked[i] = fmt.Sprintf("%q", maskValue(resourcePath, field, value))
			}
			return fmt.Errorf("looking for %v=%v in %v, the router returned an item with %v=%q",
				field, strings.Join(masked, " or "), resourcePath, field, maskValue(resourcePath, field, got))
		}
	}
	return nil
}

func ReadItemsFiltered(filter []string, resourcePath string, c Client) (*[]MikrotikItem, error) {
	if resourcePath == "" {
		return nil, errEmptyPath
	}

	// Filter format: name=value
	// REST query: name=value; name=value
	// API  query: ?=name=value; ?=name=value
	query := filter
	if c.GetTransport() == TransportAPI {
		query = make([]string, len(filter))
		for i, s := range filter {
			query[i] = "?=" + s
		}
	}
	url := &URL{Path: resourcePath, Query: query}

	var res []MikrotikItem
	err := c.SendRequest(crudRead, url, nil, &res)
	if err != nil {
		return &[]MikrotikItem{}, err
	}
	for _, s := range filter {
		field, value, _ := strings.Cut(s, "=")
		if err := checkFoundItems(res, resourcePath, field, value); err != nil {
			return &[]MikrotikItem{}, err
		}
	}

	return &res, nil
}

// PrintItems runs print on a menu with arguments (count-only, .proplist, ...)
// and query words in the form of the API without their '?' (type=ether, #|).
// The API sends '/menu/print' with the words as they are. REST cannot take
// arguments in a GET (RouterOS does not answer a GET with a body), so it
// posts to '/menu/print' with the query words in '.query'.
func PrintItems(resourcePath string, query []string, args MikrotikItem, c Client) ([]MikrotikItem, error) {
	if resourcePath == "" {
		return nil, errEmptyPath
	}

	item := MikrotikItem{}
	for k, v := range args {
		item[k] = v
	}

	var res []MikrotikItem
	var err error
	if c.GetTransport() == TransportREST {
		if len(query) > 0 {
			q, err := json.Marshal(query)
			if err != nil {
				return nil, err
			}
			item[restQueryKey] = string(q)
		}
		err = c.SendRequest(crudPost, &URL{Path: resourcePath + apiMethodName[crudRead]}, item, &res)
	} else {
		words := make([]string, len(query))
		for i, q := range query {
			words[i] = "?" + q
		}
		err = c.SendRequest(crudRead, &URL{Path: resourcePath, Query: words}, item, &res)
	}

	return res, err
}

func UpdateItem(id *ItemId, resourcePath string, item MikrotikItem, c Client) (MikrotikItem, error) {
	if id.Value == "" {
		return nil, errEmptyId
	}
	if resourcePath == "" {
		return nil, errEmptyPath
	}

	if c.GetTransport() == TransportREST {
		// /interface/vlan/*39
		resourcePath += "/" + id.Value
	} else {
		item[".id"] = id.Value
	}

	res := MikrotikItem{}
	err := c.SendRequest(crudUpdate, &URL{Path: resourcePath}, item, &res)

	return res, err
}

func DeleteItem(id *ItemId, resourcePath string, c Client) error {
	if id.Value == "" {
		return errEmptyId
	}
	if resourcePath == "" {
		return errEmptyPath
	}

	url := &URL{Path: resourcePath}

	if c.GetTransport() == TransportREST {
		// This method is used to delete the record with a specified ID from the menu encoded in the URL.
		// If the deletion has been succeeded, the server responds with an empty response.
		// For example, call to delete the record twice, on second call router will return 404 error.

		// /interface/vlan/*39
		url.Path += "/" + id.Value
	} else {
		url.Query = []string{"=.id=" + id.Value}
	}

	return c.SendRequest(crudDelete, url, nil, &MikrotikItem{})
}
