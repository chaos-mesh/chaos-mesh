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

// WARNING: DO NOT RUN THIS EXAMPLE IN PRODUCTION ENVIRONMENTS!
// This example creates actual PodChaos resources that will kill pods in your cluster.
// It is intended for testing and demonstration purposes only.
// Running this in production could cause service disruptions and data loss.

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/client/informers/externalversions"
	"github.com/chaos-mesh/chaos-mesh/pkg/client/versioned"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() (err error) {
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{},
	).ClientConfig()
	if err != nil {
		return err
	}
	clientset, err := versioned.NewForConfig(config)
	if err != nil {
		return err
	}

	const namespace = "default"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	experiments := clientset.ApiV1alpha1().Podchaos(namespace)
	factory := externalversions.NewSharedInformerFactoryWithOptions(clientset, 0, externalversions.WithNamespace(namespace))
	podChaos := factory.Api().V1alpha1().Podchaos()
	informer := podChaos.Informer()
	lister := podChaos.Lister().Podchaos(namespace)

	// Register handlers before starting the informer. Deletes can arrive as tombstones.
	_, err = informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { fmt.Println("Added", obj.(*v1alpha1.PodChaos).Name) },
		UpdateFunc: func(_, obj any) { fmt.Println("Updated", obj.(*v1alpha1.PodChaos).Name) },
		DeleteFunc: func(obj any) {
			if key, err := cache.DeletionHandlingMetaNamespaceKeyFunc(obj); err == nil {
				fmt.Println("Deleted", key)
			}
		},
	})
	if err != nil {
		return err
	}
	factory.StartWithContext(ctx)
	if !cache.WaitForCacheSync(ctx.Done(), informer.HasSynced) {
		return fmt.Errorf("sync informer: %w", ctx.Err())
	}
	existing, err := lister.List(labels.Everything())
	if err != nil {
		return err
	}
	fmt.Printf("Found %d PodChaos resources in %s\n", len(existing), namespace)

	// Create a distinct experiment each time. Only clean up the UID we created.
	created, err := experiments.Create(ctx, &v1alpha1.PodChaos{
		ObjectMeta: metav1.ObjectMeta{GenerateName: "example-pod-kill-", Namespace: namespace},
		Spec: v1alpha1.PodChaosSpec{
			Action: v1alpha1.PodKillAction,
			ContainerSelector: v1alpha1.ContainerSelector{
				PodSelector: v1alpha1.PodSelector{
					Mode: v1alpha1.OneMode,
					Selector: v1alpha1.PodSelectorSpec{
						GenericSelectorSpec: v1alpha1.GenericSelectorSpec{
							Namespaces:     []string{namespace},
							LabelSelectors: map[string]string{"app": "test-app-client-go"},
						},
					},
				},
			},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		deleteErr := experiments.Delete(cleanup, created.Name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &created.UID},
		})
		if deleteErr != nil && !apierrors.IsNotFound(deleteErr) {
			err = errors.Join(err, fmt.Errorf("delete %s: %w", created.Name, deleteErr))
		}
	}()

	// Update metadata using a fresh API read. Never mutate a cached lister object.
	const annotation = "example.update"
	timestamp := time.Now().Format(time.RFC3339Nano)
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := experiments.Get(ctx, created.Name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if current.UID != created.UID {
			return fmt.Errorf("%s was replaced", created.Name)
		}
		if current.Annotations == nil {
			current.Annotations = make(map[string]string)
		}
		current.Annotations[annotation] = timestamp
		_, err = experiments.Update(ctx, current, metav1.UpdateOptions{})
		return err
	})
	if err != nil {
		return err
	}

	// Watch delivery is asynchronous. Wait until the cache reflects the annotation.
	return wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 10*time.Second, true, func(context.Context) (bool, error) {
		cached, err := lister.Get(created.Name)
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if cached.UID != created.UID || cached.Annotations[annotation] != timestamp {
			return false, nil
		}
		fmt.Printf("Cache observed %s on %s at %s\n", cached.Spec.Action, cached.Name, timestamp)
		return true, nil
	})
}
