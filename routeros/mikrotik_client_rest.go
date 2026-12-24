package routeros

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"reflect"
	"strings"
)

type RestClient struct {
	ctx       context.Context
	HostURL   string
	Username  string
	Password  string
	Transport TransportType
	extra     *ExtraParams
	*http.Client
}

type errorResponse struct {
	Detail  string `json:"detail"`
	Error   int    `json:"error"`
	Message string `json:"message"`
}

var (
	restMethodName = map[crudMethod]string{
		crudCreate:      "PUT",
		crudRead:        "GET",
		crudUpdate:      "PATCH",
		crudDelete:      "DELETE",
		crudPost:        "POST",
		crudImport:      "POST",
		crudSign:        "POST",
		crudSignViaScep: "POST",
		crudRemove:      "POST",
		crudRevoke:      "POST",
		crudMove:        "POST",
		crudStart:       "POST",
		crudStop:        "POST",
		crudGenerateKey: "POST",
	}
)

func (c *RestClient) GetExtraParams() *ExtraParams {
	return c.extra
}

func (c *RestClient) GetTransport() TransportType {
	return c.Transport
}

func (c *RestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	var data io.Reader

	if item != nil {
		b, err := restRequestBody(item)
		if err != nil {
			return err
		}

		debugBody(c.ctx, "request body:  ", func() string {
			b, err := restRequestBody(maskItem(url.Path, item))
			if err != nil {
				return err.Error()
			}
			return string(b)
		})
		data = bytes.NewBuffer(b)
	}

	// https://mikrotik + /rest + /interface/vlan + ? + .id=*39
	// GetRestURL escapes the query, this the spaces of the path. RouterOS decodes a name in the path, but
	// the '*' of an id has to stay: it does not find %2A1 (measured on 7.25.3).
	requestUrl := c.HostURL + "/rest" + strings.Replace(url.GetRestURL(), " ", "%20", -1)
	maskedUrl := maskURL(url.Path, requestUrl)
	ColorizedDebug(c.ctx, restMethodName[method]+" request URL:  "+maskedUrl)

	req, err := http.NewRequest(restMethodName[method], requestUrl, data)
	if err != nil {
		return maskURLError(url.Path, err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(c.Username, c.Password)

	res, err := c.Do(req)
	if err != nil {
		return maskURLError(url.Path, err)
	}

	defer func() { _ = res.Body.Close() }()

	body, _ := io.ReadAll(res.Body)

	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusBadRequest {
		var errRes errorResponse

		debugBody(c.ctx, "error response body:\n", func() string { return maskJSON(url.Path, body) })

		if err = json.Unmarshal(body, &errRes); err != nil {
			return fmt.Errorf("json.Unmarshal - %v", err)
		} else {
			return fmt.Errorf("%v '%v' returned response code: %v, message: '%v', details: '%v'",
				restMethodName[method], maskedUrl, res.StatusCode, errRes.Message, errRes.Detail)
		}
	}

	debugBody(c.ctx, "response body: ", func() string { return maskJSON(url.Path, body) })

	// Cast single return values to an array.
	if !isJsonArray(body) {
		body = append([]byte{'['}, append(body, []byte{']'}...)...)
	}

	// If the requested value is a slice, then parse the JSON directly into it.
	var slice = new([]MikrotikItem)
	if result != nil && isSlice(result) {
		slice = result.(*[]MikrotikItem)
	}

	if len(body) != 0 && result != nil {
		if err = json.Unmarshal(body, &slice); err != nil {

			if e, ok := err.(*json.SyntaxError); ok {
				ColorizedDebug(c.ctx, fmt.Sprintf("json.Unmarshal(response body): syntax error at byte offset %d", e.Offset))

				if err = json.Unmarshal(EscapeChars(body), &slice); err != nil {
					return fmt.Errorf("json.Unmarshal(response body): %v", err)
				}
			} else {
				return err
			}
		}
	}

	if result != nil && !isSlice(result) && len(*slice) > 0 {
		// result.(*MikrotikItem).replace(&(*slice)[0])
		for k, v := range (*slice)[0] {
			(*result.(*MikrotikItem))[k] = v
		}
	}

	return nil
}

// maskURLError hides the secrets in the query of the URL in an error of net/http: the one of the request, or
// the one a redirect led to.
func maskURLError(path string, err error) error {
	var urlErr *neturl.Error
	if errors.As(err, &urlErr) {
		urlErr.URL = maskURL(path, urlErr.URL)
	}
	return err
}

// restQueryKey holds the query words of a print (PrintItems), as a JSON array
// of strings: REST takes '.query' only as an array and ignores a string,
// which would print every row.
const restQueryKey = ".query"

// restRequestBody marshals the item into a request body; '.query' is sent as
// the JSON array it holds.
func restRequestBody(item MikrotikItem) ([]byte, error) {
	q, ok := item[restQueryKey]
	if !ok {
		return json.Marshal(&item)
	}

	var words []string
	if err := json.Unmarshal([]byte(q), &words); err != nil {
		return nil, fmt.Errorf("%s is not a JSON array of strings: %w", restQueryKey, err)
	}

	body := make(map[string]any, len(item))
	for k, v := range item {
		body[k] = v
	}
	body[restQueryKey] = words

	return json.Marshal(body)
}

// isSlice The function returns information whether the passed parameter is a slice.
// The incoming type is a variable or pointer.
func isSlice(i any) bool {
	t := reflect.TypeOf(i)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Slice
}

// isJsonArray The function returns information about the type of JSON response.
// Based on the response, we can cast MT's response to an array of values.
// After some time, we can say that it is easier to operate with an array of values,
// since MT can return '[]' which is not obvious in the process of creating a single resource.
func isJsonArray(b []byte) bool {
	b = bytes.TrimLeft(b, " \t\r\n")
	return len(b) > 0 && b[0] == '['
}
