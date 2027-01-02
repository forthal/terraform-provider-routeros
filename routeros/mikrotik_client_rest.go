package routeros

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	neturl "net/url"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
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

// noConnectionError is the error of a request without a connection to the router, which therefore did not get it.
type noConnectionError struct{ error }

func (e noConnectionError) Unwrap() error { return e.error }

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
		crudRun:         "POST",
		crudGenerateKey: "POST",
		crudConnect:     "POST",
		crudDisconnect:  "POST",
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

	item = withoutPlaceholder(item)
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

	// The timeout of the client covers the connection, too, and its error is the same for both. After a timeout
	// net/http closes the connection, so the next request shows whether the router is still there.
	var connected atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				connected.Store(true)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}))

	res, err := c.Do(req)
	if err != nil {
		err = maskURLError(url.Path, err)
		if !connected.Load() {
			return noConnectionError{err}
		}
		return err
	}

	defer func() { _ = res.Body.Close() }()

	if res.StatusCode >= http.StatusMultipleChoices && res.StatusCode < http.StatusBadRequest {
		return c.redirectError(restMethodName[method], url.Path, maskedUrl, res)
	}

	body, err := io.ReadAll(res.Body)
	done := res.StatusCode >= http.StatusOK && res.StatusCode < http.StatusMultipleChoices
	switch isRead := !isWrite(method, url); {
	case err != nil && done && !isRead:
		// The router has done it. What follows does not need the answer: a new item is looked for by its name, a
		// signature is waited for, and the API answers an update with nothing, too.
		ColorizedDebug(c.ctx, fmt.Sprintf("the answer was cut off: %v", err))
		body = nil
	case err != nil:
		return fmt.Errorf("%s '%s' returned response code: %d, but the answer was cut off: %w",
			restMethodName[method], maskedUrl, res.StatusCode, err)
	case done && isRead && len(bytes.TrimSpace(body)) == 0:
		// Not the same as "[]", which says that there is no such item and takes a resource out of the state.
		return fmt.Errorf("%s '%s' returned response code: %d, but the answer is empty: %w",
			restMethodName[method], maskedUrl, res.StatusCode, io.ErrUnexpectedEOF)
	}

	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusBadRequest {
		var errRes errorResponse

		debugBody(c.ctx, "error response body:\n", func() string {
			return hideSecrets(maskJSON(url.Path, body), secretsIn(url.Path, item)...)
		})

		if err = json.Unmarshal(body, &errRes); err != nil {
			return fmt.Errorf("json.Unmarshal - %v", err)
		} else {
			return maskError(url.Path, item, fmt.Errorf("%v '%v' returned response code: %v, message: '%v', details: '%v'",
				restMethodName[method], maskedUrl, res.StatusCode, errRes.Message, errRes.Detail))
		}
	}

	debugBody(c.ctx, "response body: ", func() string {
		if url.quiet {
			return fmt.Sprintf("%d bytes", len(body))
		}
		return maskJSON(url.Path, body)
	})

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

const redirectAdvice = "set hosturl to the address at which the router itself answers"

// redirectError returns the error for a response code 3xx. For a redirect it has the hosturl that leads to: the target
// without the path of the request, if it ends with it. The query and a login of the target, which may be secrets, are
// left out.
func (c *RestClient) redirectError(method, path, maskedUrl string, res *http.Response) error {
	msg := fmt.Sprintf("%s '%s' returned response code: %d", method, maskedUrl, res.StatusCode)
	switch res.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
	default:
		// 300 and 304 lead nowhere.
		return fmt.Errorf("%s (%s), which is not an answer of the REST API: %s", msg, http.StatusText(res.StatusCode),
			redirectAdvice)
	}

	msg += ", a redirect"
	advice := "The provider follows no redirects, because a write would get lost: " + redirectAdvice
	if target, err := res.Location(); err == nil {
		msg += fmt.Sprintf(" to %q", target.Scheme+"://"+target.Host+target.Path)
		base, found := strings.CutSuffix(target.Path, "/rest"+path)
		hostURL := target.Scheme + "://" + target.Host + base
		// Without TLS the login would be readable, so an http:// address is no advice.
		if found && target.Scheme == "https" && hostURL != c.HostURL {
			advice += fmt.Sprintf(". If this is your router: hosturl = %q", hostURL)
		}
	}
	return fmt.Errorf("%s. %s", msg, advice)
}

// reInvalidLocation matches the errors of net/http that show the target of a redirect.
var reInvalidLocation = regexp.MustCompile(`(?i)location header|header line: "location`)

// maskURLError hides the secrets in an error of net/http: in the query of the URL of the request, and in the target
// of a redirect that is no valid URL or no valid header, which net/http shows as it is.
func maskURLError(path string, err error) error {
	var urlErr *neturl.Error
	if errors.As(err, &urlErr) {
		urlErr.URL = maskURL(path, urlErr.URL)
		if reInvalidLocation.MatchString(urlErr.Err.Error()) {
			urlErr.Err = errors.New("the server answered with a redirect to an address that is not valid: " + redirectAdvice)
		}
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
