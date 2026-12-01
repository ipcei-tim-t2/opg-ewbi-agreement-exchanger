/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package k8s

import (
	"context"
	"fmt"
	"reflect"
	"sync"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

const (
	federationAgreementResource = "federationagreements"
	resourceDiscoveryResource   = "resourcediscoveries"
)

type remoteResourceWatcher struct {
	events chan event.GenericEvent
	active sync.Map
}

// newRemoteResourceWatcher creates a new instance of remoteResourceWatcher.
func newRemoteResourceWatcher() *remoteResourceWatcher {
	return &remoteResourceWatcher{events: make(chan event.GenericEvent)}
}

// Events returns a channel that emits events for remote resource changes.
func (w *remoteResourceWatcher) Events() <-chan event.GenericEvent {
	return w.events
}

// Start begins watching for changes to a specific remote resource and emits events when changes occur.
func (w *remoteResourceWatcher) Start(
	ctx context.Context,
	dynClient dynamic.Interface,
	namespace, remoteName, localName, localNamespace, group, version, resource string,
) error {
	watchKey := fmt.Sprintf("%s/%s/%s/%s", resource, namespace, remoteName, localName)
	cancelCtx, cancel := context.WithCancel(ctx)
	if _, loaded := w.active.LoadOrStore(watchKey, cancel); loaded {
		cancel()
		return nil
	}

	gvr := schema.GroupVersionResource{Group: group, Version: version, Resource: resource}
	factory := dynamicinformer.NewFilteredDynamicSharedInformerFactory(dynClient, 0, namespace, nil)
	informer := factory.ForResource(gvr).Informer()
	if _, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj interface{}) {
			newResource, ok := obj.(*unstructured.Unstructured)
			if !ok || newResource.GetName() != remoteName {
				return
			}
			select {
			case w.events <- event.GenericEvent{Object: &unstructured.Unstructured{
				Object: map[string]interface{}{
					"metadata": map[string]interface{}{
						"name":      localName,
						"namespace": localNamespace,
					},
				},
			}}:
			case <-cancelCtx.Done():
			}
		},
		UpdateFunc: func(oldObj, newObj interface{}) {
			oldResource, okOld := oldObj.(*unstructured.Unstructured)
			newResource, okNew := newObj.(*unstructured.Unstructured)
			if !okOld || !okNew || newResource.GetName() != remoteName {
				return
			}
			if reflect.DeepEqual(oldResource.Object["status"], newResource.Object["status"]) {
				return
			}
			select {
			case w.events <- event.GenericEvent{Object: &unstructured.Unstructured{
				Object: map[string]interface{}{
					"metadata": map[string]interface{}{
						"name":      localName,
						"namespace": localNamespace,
					},
				},
			}}:
			case <-cancelCtx.Done():
			}
		},
	}); err != nil {
		w.active.CompareAndDelete(watchKey, cancel)
		cancel()
		return fmt.Errorf("register remote resource event handler: %w", err)
	}
	go informer.Run(cancelCtx.Done())
	return nil
}

// Has checks if the watcher is currently active for the specified resource.
func (w *remoteResourceWatcher) Has(namespace, remoteName, localName, resource string) bool {
	watchKey := fmt.Sprintf("%s/%s/%s/%s", resource, namespace, remoteName, localName)
	_, ok := w.active.Load(watchKey)
	return ok
}

// Stop stops watching for changes to a specific remote resource and removes it from the active watchers.
func (w *remoteResourceWatcher) Stop(namespace, remoteName, localName, resource string) bool {
	watchKey := fmt.Sprintf("%s/%s/%s/%s", resource, namespace, remoteName, localName)
	cancelValue, loaded := w.active.LoadAndDelete(watchKey)
	if !loaded {
		return false
	}
	cancel, ok := cancelValue.(context.CancelFunc)
	if !ok {
		return false
	}
	cancel()
	return true
}

var (
	federationAgreementWatcher = newRemoteResourceWatcher()
	resourceDiscoveryWatcher   = newRemoteResourceWatcher()

	FederationAgreementRemoteEvents = federationAgreementWatcher.Events()
	ResourceDiscoveryEvents         = resourceDiscoveryWatcher.Events()
)

// watcherForResource returns the appropriate remoteResourceWatcher for the given resource type.
func watcherForResource(resource string) (*remoteResourceWatcher, bool) {
	switch resource {
	case federationAgreementResource:
		return federationAgreementWatcher, true
	case resourceDiscoveryResource:
		return resourceDiscoveryWatcher, true
	default:
		return nil, false
	}
}
