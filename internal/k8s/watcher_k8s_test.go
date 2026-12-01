package k8s

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

func TestRemoteResourceWatcherEmitsOnlyOnStatusChanges(t *testing.T) {
	const (
		remoteNamespace = "remote-ns"
		remoteName      = "remote-resource"
		localNamespace  = "local-ns"
		localName       = "local-resource"
	)
	gvr := schema.GroupVersionResource{
		Group:    "example.test",
		Version:  "v1",
		Resource: "resourcediscoveries",
	}
	remoteResource := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "example.test/v1",
		"kind":       "ResourceDiscovery",
		"metadata": map[string]interface{}{
			"name":      remoteName,
			"namespace": remoteNamespace,
		},
		"spec":   map[string]interface{}{"value": "old"},
		"status": map[string]interface{}{"state": "pending"},
	}}
	dynClient := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), remoteResource)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watcher := newRemoteResourceWatcher()
	if err := watcher.Start(ctx, dynClient, remoteNamespace, remoteName, localName, localNamespace,
		gvr.Group, gvr.Version, gvr.Resource); err != nil {
		t.Fatalf("start watcher: %v", err)
	}
	defer watcher.Stop(remoteNamespace, remoteName, localName, gvr.Resource)

	select {
	case event := <-watcher.Events():
		if got := event.Object.GetName(); got != localName {
			t.Errorf("initial event name = %q, want %q", got, localName)
		}
		if got := event.Object.GetNamespace(); got != localNamespace {
			t.Errorf("initial event namespace = %q, want %q", got, localNamespace)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for initial watcher event")
	}

	waitForDynamicWatch(t, dynClient, gvr)

	resourceClient := dynClient.Resource(gvr).Namespace(remoteNamespace)
	specUpdate := remoteResource.DeepCopy()
	specUpdate.Object["spec"] = map[string]interface{}{"value": "new"}
	if _, err := resourceClient.Update(ctx, specUpdate, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update remote spec: %v", err)
	}

	statusUpdate := specUpdate.DeepCopy()
	statusUpdate.Object["status"] = map[string]interface{}{"state": "ready"}
	if _, err := resourceClient.Update(ctx, statusUpdate, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("update remote status: %v", err)
	}

	select {
	case event := <-watcher.Events():
		if got := event.Object.GetName(); got != localName {
			t.Errorf("event name = %q, want %q", got, localName)
		}
		if got := event.Object.GetNamespace(); got != localNamespace {
			t.Errorf("event namespace = %q, want %q", got, localNamespace)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for status-change event")
	}

	select {
	case <-watcher.Events():
		t.Fatal("unexpected event for spec-only change")
	case <-time.After(100 * time.Millisecond):
	}

	if !watcher.Stop(remoteNamespace, remoteName, localName, gvr.Resource) {
		t.Fatal("expected active watcher to stop")
	}
	if watcher.Has(remoteNamespace, remoteName, localName, gvr.Resource) {
		t.Fatal("watcher remains active after stop")
	}
	if err := watcher.Start(ctx, dynClient, remoteNamespace, remoteName, localName, localNamespace,
		gvr.Group, gvr.Version, gvr.Resource); err != nil {
		t.Fatalf("restart watcher: %v", err)
	}
	select {
	case event := <-watcher.Events():
		if got := event.Object.GetName(); got != localName {
			t.Errorf("restarted event name = %q, want %q", got, localName)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for event after watcher restart")
	}
}

func waitForDynamicWatch(t *testing.T, dynClient *dynamicfake.FakeDynamicClient, gvr schema.GroupVersionResource) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, action := range dynClient.Actions() {
			if action.GetVerb() == "watch" && action.GetResource() == gvr {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for remote informer to start watching")
}
