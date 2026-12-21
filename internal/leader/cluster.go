package leader

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/camus-cms/camus/internal/transport"
)

// serviceAccount is where Kubernetes puts the token, the CA and the namespace of the service account into a pod.
const serviceAccount = "/var/run/secrets/kubernetes.io/serviceaccount"

// Cluster is the API server of the Kubernetes cluster the pod runs in, reached with the token of its service account.
// It speaks the JSON of the API itself: the election needs a Lease and an EndpointSlice, not all of client-go.
type Cluster struct {
	URL       string // https://10.43.0.1:443
	Namespace string // of the pod: the Lease and the EndpointSlice are there
	// TokenFile is read for every request, since the kubelet renews the token; "": none is sent (the tests).
	TokenFile string
	Client    *http.Client
}

// InCluster is the cluster of the pod, as Kubernetes tells it every pod: the address of the API server in the
// environment, the token, the CA and the namespace in the files of the service account.
func InCluster() (*Cluster, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if host == "" || port == "" {
		return nil, errors.New("not in a Kubernetes pod: KUBERNETES_SERVICE_HOST and _PORT are not set")
	}
	ca, err := os.ReadFile(serviceAccount + "/ca.crt")
	if err != nil {
		return nil, fmt.Errorf("the CA of the cluster (is the token of the service account mounted?): %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("%s/ca.crt holds no certificate", serviceAccount)
	}
	namespace, err := os.ReadFile(serviceAccount + "/namespace")
	if err != nil {
		return nil, err
	}
	toAPI := transport.HTTPClient(10 * time.Second)
	toAPI.Transport.(*http.Transport).TLSClientConfig.RootCAs = pool
	return &Cluster{
		URL:       "https://" + net.JoinHostPort(host, port),
		Namespace: strings.TrimSpace(string(namespace)),
		TokenFile: serviceAccount + "/token",
		Client:    toAPI,
	}, nil
}

// StatusError is an answer of the API server that is no success: 404 for an object that is not there, 409 for one
// that changed since it was read, 403 when the role of the service account lacks the verb.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%d %s: %s", e.Code, http.StatusText(e.Code), e.Message)
}

// isStatus says whether err is an answer of the API server with that code.
func isStatus(err error, code int) bool {
	var status *StatusError
	return errors.As(err, &status) && status.Code == code
}

// path is the address of an object of the namespace in the API group and version (name "": of the collection).
func (c *Cluster) path(groupVersion, resource, name string) string {
	path := "/apis/" + groupVersion + "/namespaces/" + c.Namespace + "/" + resource
	if name != "" {
		path += "/" + name
	}
	return path
}

// do sends in (nil: no body) to the API server and reads the answer into out (nil: it is dropped).
func (c *Cluster) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.TokenFile != "" {
		token, err := os.ReadFile(c.TokenFile)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var status struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &status) != nil || status.Message == "" {
			status.Message = strings.TrimSpace(string(data))
		}
		return &StatusError{Code: resp.StatusCode, Message: status.Message}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
