package routeros

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

func newApiClient(ctx context.Context, hostUrl, user, pass string, useTLS bool) (*ApiClient, error) {
	return newApiClientTimeout(ctx, hostUrl, user, pass, useTLS, time.Minute)
}

// newApiClientTimeout connects as the provider does, with rest_timeout.
func newApiClientTimeout(ctx context.Context, hostUrl, user, pass string, useTLS bool,
	timeout time.Duration) (*ApiClient, error) {
	api := &ApiClient{
		ctx:       ctx,
		HostURL:   hostUrl,
		Username:  user,
		Password:  pass,
		Transport: TransportAPI,
		timeout:   timeout,
	}
	var err error
	api.Client, err = dialAPI(api.HostURL, api.Username, api.Password, useTLS,
		&tls.Config{InsecureSkipVerify: true}, timeout)
	if err != nil {
		return nil, err
	}
	api.Async()
	return api, nil
}

func newRestClient(ctx context.Context, hostUrl, user, pass string) *RestClient {
	return &RestClient{
		ctx:       ctx,
		HostURL:   hostUrl,
		Username:  user,
		Password:  pass,
		Transport: TransportREST,
		Client: &http.Client{
			Timeout: time.Minute,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true,
				},
			},
		},
	}
}

func TestAccClientTransport_SendRequest(t *testing.T) {
	// It needs a router, like the acceptance tests.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)
	ctx := context.Background()
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))[1]
	user := os.Getenv("ROS_USERNAME")
	pass := os.Getenv("ROS_PASSWORD")
	api, err := newApiClient(ctx, testHostPort(host, "ROS_TEST_API_PORT", "8728"), user, pass, false)
	if err != nil {
		t.Fatal(err)
	}
	apis, err := newApiClient(ctx, testHostPort(host, "ROS_TEST_APIS_PORT", "8729"), user, pass, true)
	if err != nil {
		t.Fatal(err)
	}
	rest := newRestClient(ctx, "https://"+testHostPort(host, "ROS_TEST_REST_PORT", "443"), user, pass)

	type fields struct {
		Transport TransportType
		Client    interface{}
	}
	type args struct {
		method crudMethod
		url    *URL
		item   MikrotikItem
		result interface{}
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		wantErr bool
	}{
		{
			name:    "Test API connection",
			fields:  fields{TransportAPI, api},
			args:    args{crudRead, &URL{Path: "/system/resource"}, nil, &[]MikrotikItem{}},
			wantErr: false,
		},
		{
			name:    "Test APIs connection",
			fields:  fields{TransportAPI, apis},
			args:    args{crudRead, &URL{Path: "/system/resource"}, nil, &[]MikrotikItem{}},
			wantErr: false,
		},
		{
			name:    "Test REST connection",
			fields:  fields{TransportREST, rest},
			args:    args{crudRead, &URL{Path: "/system/resource"}, nil, &MikrotikItem{}},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := tt.fields.Client.(Client)
			if err := c.SendRequest(tt.args.method, tt.args.url, tt.args.item, tt.args.result); (err != nil) != tt.wantErr {
				t.Fatalf("SendRequest() error = %v, wantErr %v", err, tt.wantErr)
			}
			var info MikrotikItem
			if tt.fields.Transport == TransportAPI {
				if len(*tt.args.result.(*[]MikrotikItem)) == 0 {
					t.Fatalf("Response is empty.")
				}
				info = (*tt.args.result.(*[]MikrotikItem))[0]
			} else {
				info = *tt.args.result.(*MikrotikItem)
			}
			fmt.Printf("\t\t::: %v %v, RouterOS: %v at %v :::\n", info["platform"], info["board-name"], info["version"], info["build-time"])
		})
	}
}

// A connection idle for longer than the request timeout keeps working: the
// timeout applies to a request, not to the wait between requests.
func TestAccClientTransport_IdleAPI(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))[1]
	for _, tls := range []bool{false, true} {
		port, def := "ROS_TEST_API_PORT", "8728"
		if tls {
			port, def = "ROS_TEST_APIS_PORT", "8729"
		}
		api, err := newApiClientTimeout(context.Background(), testHostPort(host, port, def),
			os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"), tls, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if i > 0 {
				time.Sleep(3 * time.Second)
			}
			if err := api.SendRequest(crudRead, &URL{Path: "/system/identity"}, nil, &[]MikrotikItem{}); err != nil {
				t.Fatalf("tls=%v, request %d: %v", tls, i+1, err)
			}
		}
		api.Close()
	}
}
