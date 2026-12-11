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

package podnetworkchaos

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-logr/logr"
	"github.com/pkg/errors"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/ipset"
	"github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/iptable"
	tcpkg "github.com/chaos-mesh/chaos-mesh/controllers/podnetworkchaos/tc"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/chaosdaemon"
	"github.com/chaos-mesh/chaos-mesh/controllers/utils/recorder"
	chaosdaemonclient "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/client"
	pbutils "github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/netem"
	"github.com/chaos-mesh/chaos-mesh/pkg/chaosdaemon/pb"
	"github.com/chaos-mesh/chaos-mesh/pkg/netem"
)

const (
	invalidNetemSpecMsg = "invalid spec for netem action, at least one is required from delay, loss, duplicate, corrupt"
)

// Reconciler applys podnetworkchaos
type Reconciler struct {
	client.Client
	Recorder recorder.ChaosRecorder

	Log                      logr.Logger
	AllowHostNetworkTesting  bool
	ChaosDaemonClientBuilder *chaosdaemon.ClientBuilder
}

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	obj := &v1alpha1.PodNetworkChaos{}

	if err := r.Client.Get(ctx, req.NamespacedName, obj); err != nil {
		if apierrors.IsNotFound(err) {
			r.Log.Info("chaos not found")
		} else {
			// TODO: handle this error
			r.Log.Error(err, "unable to get chaos")
		}
		return ctrl.Result{}, nil
	}

	if obj.ObjectMeta.Generation <= obj.Status.ObservedGeneration && obj.Status.FailedMessage == "" {
		r.Log.Info("the target pod has been up to date", "pod", obj.Namespace+"/"+obj.Name)
		return ctrl.Result{}, nil
	}

	r.Log.Info("updating podnetworkchaos", "pod", obj.Namespace+"/"+obj.Name, "spec", obj.Spec)

	pod := &corev1.Pod{}

	err := r.Client.Get(ctx, types.NamespacedName{
		Name:      obj.Name,
		Namespace: obj.Namespace,
	}, pod)
	if err != nil {
		r.Log.Error(err, "fail to find pod")
		return ctrl.Result{}, nil
	}

	failedMessage := ""
	observedGeneration := obj.ObjectMeta.Generation
	defer func() {
		if err != nil {
			failedMessage = err.Error()
		}

		updateError := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
			obj := &v1alpha1.PodNetworkChaos{}

			if err := r.Client.Get(context.TODO(), req.NamespacedName, obj); err != nil {
				r.Log.Error(err, "unable to get chaos")
				return err
			}

			obj.Status.FailedMessage = failedMessage
			obj.Status.ObservedGeneration = observedGeneration

			return r.Client.Status().Update(context.TODO(), obj)
		})

		if updateError != nil {
			r.Log.Error(updateError, "fail to update")
			r.Recorder.Event(obj, recorder.Failed{
				Activity: "update status",
				Err:      updateError.Error(),
			})
		}

		r.Recorder.Event(obj, recorder.Updated{
			Field: "ObservedGeneration and FailedMessage",
		})
	}()

	if !r.AllowHostNetworkTesting {
		if pod.Spec.HostNetwork {
			err = errors.Errorf("It's dangerous to inject network chaos on a pod(%s/%s) with `hostNetwork`", pod.Namespace, pod.Name)
			r.Log.Error(err, "fail to inject network chaos")
			r.Recorder.Event(obj, recorder.Failed{
				Activity: "inject network chaos",
				Err:      err.Error(),
			})
			return ctrl.Result{}, nil
		}
	}

	pbClient, err := r.ChaosDaemonClientBuilder.Build(ctx, pod, &types.NamespacedName{
		Name:      obj.Name,
		Namespace: obj.Namespace,
	})
	if err != nil {
		r.Recorder.Event(obj, recorder.Failed{
			Activity: "create chaos daemon client",
			Err:      err.Error(),
		})
		return ctrl.Result{Requeue: true}, nil
	}
	defer pbClient.Close()

	err = r.SetIPSets(ctx, pod, obj, pbClient)
	if err != nil {
		err = errors.Wrapf(err, "failed to apply for pod %s/%s", pod.Namespace, pod.Name)
		r.Log.Error(err, "fail to set ipsets")
		r.Recorder.Event(obj, recorder.Failed{
			Activity: "set ipsets",
			Err:      err.Error(),
		})
		return ctrl.Result{Requeue: true}, nil
	}

	err = r.SetIptables(ctx, pod, obj, pbClient)
	if err != nil {
		err = errors.Wrapf(err, "failed to apply for pod %s/%s", pod.Namespace, pod.Name)
		r.Log.Error(err, "fail to set iptables")
		r.Recorder.Event(obj, recorder.Failed{
			Activity: "set iptables",
			Err:      err.Error(),
		})
		return ctrl.Result{Requeue: true}, nil
	}

	err = r.SetTcs(ctx, pod, obj, pbClient)
	if err != nil {
		err = errors.Wrapf(err, "failed to apply for pod %s/%s", pod.Namespace, pod.Name)
		r.Recorder.Event(obj, recorder.Failed{
			Activity: "set tc",
			Err:      err.Error(),
		})
		return ctrl.Result{Requeue: true}, nil
	}

	return ctrl.Result{}, nil
}

// SetIPSets sets ipset on pod
func (r *Reconciler) SetIPSets(ctx context.Context, pod *corev1.Pod, chaos *v1alpha1.PodNetworkChaos, chaosdaemonClient chaosdaemonclient.ChaosDaemonClientInterface) error {
	ipsets := []*pb.IPSet{}
	for _, ipset := range chaos.Spec.IPSets {
		cidrAndPorts := []*pb.CidrAndPort{}
		for _, cidrAndPort := range ipset.CidrAndPorts {
			cidrAndPorts = append(cidrAndPorts, &pb.CidrAndPort{
				Cidr: cidrAndPort.Cidr,
				Port: uint32(cidrAndPort.Port),
			})
		}
		ipsets = append(ipsets, &pb.IPSet{
			Name:         ipset.Name,
			Type:         string(ipset.IPSetType),
			Cidrs:        ipset.Cidrs,
			CidrAndPorts: cidrAndPorts,
			SetNames:     ipset.SetNames,
		})
	}
	return ipset.FlushIPSets(ctx, chaosdaemonClient, pod, ipsets)
}

// SetIptables sets iptables on pod
func (r *Reconciler) SetIptables(ctx context.Context, pod *corev1.Pod, chaos *v1alpha1.PodNetworkChaos, chaosdaemonClient chaosdaemonclient.ChaosDaemonClientInterface) error {
	chains := []*pb.Chain{}
	for _, chain := range chaos.Spec.Iptables {
		pbChain, err := buildIptablesChain(chain)
		if err != nil {
			r.Log.Error(err, "invalid iptables chain")
			return err
		}
		chains = append(chains, pbChain)
	}
	return iptable.SetIptablesChains(ctx, chaosdaemonClient, pod, chains)
}

func buildIptablesChain(chain v1alpha1.RawIptables) (*pb.Chain, error) {
	var direction pb.Chain_Direction
	switch chain.Direction {
	case v1alpha1.Input:
		direction = pb.Chain_INPUT
	case v1alpha1.Output:
		direction = pb.Chain_OUTPUT
	default:
		return nil, errors.Errorf("unknown direction %s", string(chain.Direction))
	}

	if err := validateRawIptablesPorts(chain); err != nil {
		return nil, err
	}

	var target, protocol, fallbackTarget string
	switch chain.PartitionBehavior {
	case "", v1alpha1.DropPartitionBehavior:
		target = "DROP"
		protocol = chain.Protocol
	case v1alpha1.RejectPartitionBehavior:
		target = "REJECT --reject-with tcp-reset"
		protocol = "tcp"
		fallbackTarget = "REJECT"
	default:
		return nil, errors.Errorf("unknown partition behavior %s", string(chain.PartitionBehavior))
	}

	ipVersion, err := parseIPVersion(chain.IPVersion)
	if err != nil {
		return nil, err
	}

	return &pb.Chain{
		Name:             chain.Name,
		Ipsets:           chain.IPSets,
		Direction:        direction,
		Target:           target,
		Protocol:         protocol,
		SourcePorts:      joinPorts(chain.SourcePorts),
		DestinationPorts: joinPorts(chain.DestinationPorts),
		Device:           chain.Device,
		FallbackTarget:   fallbackTarget,
		IpVersion:        ipVersion,
		Optional:         chain.Optional,
	}, nil
}

func joinPorts(ports []uint16) string {
	if len(ports) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ports))
	for _, port := range ports {
		parts = append(parts, strconv.Itoa(int(port)))
	}
	return strings.Join(parts, ",")
}

// validateRawIptablesPorts mirrors the NetworkChaos webhook rules for
// PodNetworkChaos rules created directly, so invalid port filters fail
// instead of silently matching all traffic.
func validateRawIptablesPorts(chain v1alpha1.RawIptables) error {
	for _, port := range append(append([]uint16{}, chain.SourcePorts...), chain.DestinationPorts...) {
		if port == 0 {
			return errors.Errorf("port must be between 1 and 65535")
		}
	}
	if chain.Protocol != "" && chain.Protocol != "tcp" && chain.Protocol != "udp" {
		return errors.Errorf("unknown protocol %s", chain.Protocol)
	}
	hasPorts := len(chain.SourcePorts) > 0 || len(chain.DestinationPorts) > 0
	if hasPorts && chain.Protocol == "" {
		return errors.Errorf("protocol must be specified when sourcePorts or destinationPorts is set")
	}
	if chain.PartitionBehavior == v1alpha1.RejectPartitionBehavior {
		if hasPorts {
			return errors.Errorf("sourcePorts and destinationPorts cannot be used with reject partition behavior")
		}
		if chain.Protocol != "" && chain.Protocol != "tcp" {
			return errors.Errorf("protocol must be tcp when partition behavior is reject")
		}
	}
	return nil
}

func parseIPVersion(version v1alpha1.IPVersion) (pb.IpVersion, error) {
	switch version {
	case "", v1alpha1.IPv4:
		return pb.IpVersion_IPv4, nil
	case v1alpha1.IPv6:
		return pb.IpVersion_IPv6, nil
	default:
		return pb.IpVersion_IPv4, errors.Errorf("unknown ip version %s", string(version))
	}
}

// SetTcs sets traffic control related chaos on pod
func (r *Reconciler) SetTcs(ctx context.Context, pod *corev1.Pod, chaos *v1alpha1.PodNetworkChaos, chaosdaemonClient chaosdaemonclient.ChaosDaemonClientInterface) error {
	tcs := []*pb.Tc{}
	for _, tc := range chaos.Spec.TrafficControls {
		if tc.Type == v1alpha1.Bandwidth {
			tbf, err := netem.FromBandwidth(tc.Bandwidth)
			if err != nil {
				return err
			}
			tcs = append(tcs, &pb.Tc{
				Type:            pb.Tc_BANDWIDTH,
				Tbf:             tbf,
				Ipset:           tc.IPSet,
				IpsetV6:         tc.IPSetV6,
				Device:          tc.Device,
				IpsetOptional:   tc.IPSetOptional,
				IpsetV6Optional: tc.IPSetV6Optional,
			})
		} else if tc.Type == v1alpha1.Netem {
			netem, err := mergeNetem(tc.TcParameter)
			if err != nil {
				return err
			}
			tcs = append(tcs, &pb.Tc{
				Type:            pb.Tc_NETEM,
				Netem:           netem,
				Ipset:           tc.IPSet,
				IpsetV6:         tc.IPSetV6,
				Device:          tc.Device,
				IpsetOptional:   tc.IPSetOptional,
				IpsetV6Optional: tc.IPSetV6Optional,
			})
		} else {
			return errors.New("unknown tc type")
		}
	}

	r.Log.Info("setting tcs", "tcs", tcs)
	return tcpkg.SetTcs(ctx, chaosdaemonClient, pod, tcs)
}

// NetemSpec defines the interface to convert to a Netem protobuf
type NetemSpec interface {
	ToNetem() (*pb.Netem, error)
}

// mergeNetem calls ToNetem on all non nil network emulation specs and merges them into one request.
func mergeNetem(spec v1alpha1.TcParameter) (*pb.Netem, error) {
	// NOTE: a cleaner way like
	// emSpecs = []NetemSpec{spec.Delay, spec.Loss} won't work.
	// Because in the for _, spec := range emSpecs loop,
	// spec != nil would always be true.
	// See https://stackoverflow.com/questions/13476349/check-for-nil-and-nil-interface-in-go
	// And https://groups.google.com/forum/#!topic/golang-nuts/wnH302gBa4I/discussion
	// > In short: If you never store (*T)(nil) in an interface, then you can reliably use comparison against nil
	var emSpecs []*pb.Netem
	if spec.Delay != nil {
		em, err := netem.FromDelay(spec.Delay)
		if err != nil {
			return nil, err
		}
		emSpecs = append(emSpecs, em)
	}
	if spec.Loss != nil {
		em, err := netem.FromLoss(spec.Loss)
		if err != nil {
			return nil, err
		}
		emSpecs = append(emSpecs, em)
	}
	if spec.Duplicate != nil {
		em, err := netem.FromDuplicate(spec.Duplicate)
		if err != nil {
			return nil, err
		}
		emSpecs = append(emSpecs, em)
	}
	if spec.Corrupt != nil {
		em, err := netem.FromCorrupt(spec.Corrupt)
		if err != nil {
			return nil, err
		}
		emSpecs = append(emSpecs, em)
	}
	if spec.Rate != nil {
		em, err := netem.FromRate(spec.Rate)
		if err != nil {
			return nil, err
		}
		emSpecs = append(emSpecs, em)
	}
	if len(emSpecs) == 0 {
		return nil, errors.New(invalidNetemSpecMsg)
	}

	merged := &pb.Netem{}
	for _, em := range emSpecs {
		merged = pbutils.MergeNetem(merged, em)
	}
	return merged, nil
}
