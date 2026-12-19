// Copyright 2021 Chaos Mesh Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//

package physicalmachinechaos

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	"go.uber.org/fx"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	impltypes "github.com/chaos-mesh/chaos-mesh/controllers/chaosimpl/types"
	"github.com/chaos-mesh/chaos-mesh/controllers/config"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/controller"
)

var _ impltypes.ChaosImpl = (*Impl)(nil)

const defaultRequestTimeout = 5 * time.Second

var errMissingUID = errors.New("spec.uid is empty; check the PhysicalMachineChaos mutating webhook")

type Impl struct {
	client.Client
	Log logr.Logger
}

func (impl *Impl) Apply(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	impl.Log.Info("apply physical machine chaos")

	physicalMachineChaos := obj.(*v1alpha1.PhysicalMachineChaos)
	if physicalMachineChaos.IsOneShot() && records[index].InjectedCount > 0 {
		return v1alpha1.Injected, nil
	}
	if physicalMachineChaos.Spec.UID == nil || *physicalMachineChaos.Spec.UID == "" {
		return v1alpha1.NotInjected, errMissingUID
	}
	var address string
	// For compatibility with older versions, we now have two ways to select the address
	// of the physical machine, so there will be two possible values for the records:
	//
	// 1. when using address directly, values in records are IP
	// 2. when using selector, values in records are NamespacedName
	if len(physicalMachineChaos.Spec.Address) > 0 {
		address = records[index].Id
	} else {
		var physicalMachine v1alpha1.PhysicalMachine
		namespacedName, err := controller.ParseNamespacedName(records[index].Id)
		if err != nil {
			return v1alpha1.NotInjected, err
		}
		err = impl.Get(ctx, namespacedName, &physicalMachine)
		if err != nil {
			// TODO: handle this error
			return v1alpha1.NotInjected, err
		}
		address = physicalMachine.Spec.Address
	}

	path, requestBody, err := buildChaosdAttackRequest(physicalMachineChaos.Spec)
	if err != nil {
		return v1alpha1.NotInjected, err
	}

	url := address + path
	impl.Log.Info("HTTP request", "address", address, "action", physicalMachineChaos.Spec.Action)

	timeout, err := attackRequestTimeout(&physicalMachineChaos.Spec)
	if err != nil {
		return v1alpha1.NotInjected, err
	}
	statusCode, body, err := impl.doHTTPRequest(ctx, http.MethodPost, url, bytes.NewReader(requestBody), timeout)
	if err != nil {
		return v1alpha1.NotInjected, errors.Wrap(err, body)
	}

	if statusCode != http.StatusOK {
		err = errors.New("HTTP status is not OK")
		impl.Log.Error(err, body)
		return v1alpha1.NotInjected, errors.Wrap(err, body)
	}

	return v1alpha1.Injected, nil
}

func (impl *Impl) Recover(ctx context.Context, index int, records []*v1alpha1.Record, obj v1alpha1.InnerObject) (v1alpha1.Phase, error) {
	impl.Log.Info("recover physical machine chaos")

	physicalMachineChaos := obj.(*v1alpha1.PhysicalMachineChaos)
	if physicalMachineChaos.IsOneShot() {
		return v1alpha1.NotInjected, nil
	}
	uid := physicalMachineChaos.Spec.UID
	if uid == nil || *uid == "" {
		return v1alpha1.Injected, errMissingUID
	}
	var address string
	if len(physicalMachineChaos.Spec.Address) > 0 {
		address = records[index].Id
	} else {
		var physicalMachine v1alpha1.PhysicalMachine
		namespacedName, err := controller.ParseNamespacedName(records[index].Id)
		if err != nil {
			return v1alpha1.Injected, err
		}
		err = impl.Get(ctx, namespacedName, &physicalMachine)
		if err != nil {
			// TODO: handle this error
			return v1alpha1.Injected, err
		}
		address = physicalMachine.Spec.Address
	}

	url := fmt.Sprintf("%s/api/attack/%s", address, *uid)
	statusCode, body, err := impl.doHTTPRequest(ctx, http.MethodDelete, url, nil, defaultRequestTimeout)
	if err != nil {
		return v1alpha1.Injected, errors.Wrap(err, body)
	}

	if statusCode == http.StatusNotFound {
		impl.Log.Info("experiment not found", "uid", *uid)
	} else if statusCode != http.StatusOK {
		err = errors.New("HTTP status is not OK")
		impl.Log.Error(err, body)
		return v1alpha1.Injected, errors.Wrap(err, body)
	}

	return v1alpha1.NotInjected, nil
}

// Timed network-down requests complete only after chaosd brings the interface back up.
func attackRequestTimeout(spec *v1alpha1.PhysicalMachineChaosSpec) (time.Duration, error) {
	if spec.Action != v1alpha1.PMNetworkDownAction || spec.NetworkDown == nil {
		return defaultRequestTimeout, nil
	}
	duration, err := spec.NetworkDown.DownDuration()
	if err != nil {
		return 0, err
	}
	return min(duration, math.MaxInt64-defaultRequestTimeout) + defaultRequestTimeout, nil
}

func (impl *Impl) doHTTPRequest(ctx context.Context, method, url string, data io.Reader, timeout time.Duration) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, data)
	if err != nil {
		impl.Log.Error(err, "fail to generate HTTP request")
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	var httpClient *http.Client
	if config.ControllerCfg.ChaosdSecurityMode {
		httpClient, err = securityHTTPClient(url)
		if err != nil {
			impl.Log.Error(err, "generate HTTPS client")
			return 0, "", err
		}
	} else {
		httpClient = &http.Client{}
	}
	httpClient.Timeout = timeout

	resp, err := httpClient.Do(req)
	if err != nil {
		impl.Log.Error(err, "do HTTP request")
		return 0, "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}
	impl.Log.Info("HTTP response", "url", url, "status", resp.Status, "body", string(body))

	return resp.StatusCode, string(body), nil
}

func securityHTTPClient(url string) (*http.Client, error) {
	if !strings.Contains(url, "https") {
		return nil, errors.Errorf("a secure url should begin with `https` rather than `http`, url: %s", url)
	}

	pair, err := tls.LoadX509KeyPair(config.ControllerCfg.ChaosdClientCert, config.ControllerCfg.ChaosdClientKey)
	if err != nil {
		return nil, errors.Wrap(err, "load x509 key pair failed")
	}

	pool := x509.NewCertPool()
	ca, err := os.ReadFile(config.ControllerCfg.ChaosdCACert)
	if err != nil {
		return nil, errors.Wrap(err, "read ChaosdCACert file failed")
	}
	pool.AppendCertsFromPEM(ca)

	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:      pool,
				Certificates: []tls.Certificate{pair},
				ServerName:   "chaosd.chaos-mesh.org",
			},
		},
	}, nil
}

func NewImpl(c client.Client, log logr.Logger) *impltypes.ChaosImplPair {
	return &impltypes.ChaosImplPair{
		Name:   "physicalmachinechaos",
		Object: &v1alpha1.PhysicalMachineChaos{},
		Impl: &Impl{
			Client: c,
			Log:    log.WithName("physicalmachinechaos"),
		},
	}
}

var Module = fx.Provide(
	fx.Annotated{
		Group:  "impl",
		Target: NewImpl,
	},
)
