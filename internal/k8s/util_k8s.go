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
	"errors"
	"fmt"

	ewbiv1alpha1 "github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/api/operator/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// buildHostClient builds a Kubernetes client for the host cluster using the provided K8sOptions and secret namespace.
func buildHostClient(ctx context.Context, options *ewbiv1alpha1.K8sOptions, secretNamespace string, localClient client.Client, scheme *runtime.Scheme) (client.Client, dynamic.Interface, error) {
	if options == nil {
		return nil, nil, errors.New("k8sOptions is required")
	}
	if options.SecretName == "" {
		return nil, nil, errors.New("k8sOptions.secretName is required")
	}
	kubeconfigBytes, err := GetKubeconfigFromSecret(ctx, localClient, options.SecretName, secretNamespace)
	if err != nil {
		return nil, nil, err
	}
	return BuildClientWithKubeconfig(kubeconfigBytes, options.ContextName, scheme)
}

// GetKubeconfigFromSecret retrieves the kubeconfig from the specified secret in the given namespace.
func GetKubeconfigFromSecret(ctx context.Context, c client.Client, secretName, namespace string) ([]byte, error) {
	var secret corev1.Secret
	if err := c.Get(ctx, types.NamespacedName{Name: secretName, Namespace: namespace}, &secret); err != nil {
		return nil, err
	}
	kubeconfig, exists := secret.Data["kubeconfig"]
	if !exists {
		return nil, errors.New("kubeconfig not found in secret")
	}
	return kubeconfig, nil
}

// BuildClientWithKubeconfig builds a Kubernetes client and dynamic client from the provided kubeconfig bytes and optional context name.
func BuildClientWithKubeconfig(kubeconfigBytes []byte, contextName string, scheme *runtime.Scheme) (client.Client, dynamic.Interface, error) {
	config, err := clientcmd.NewClientConfigFromBytes(kubeconfigBytes)
	if err != nil {
		return nil, nil, err
	}
	if contextName != "" {
		rawConfig, err := config.RawConfig()
		if err != nil {
			return nil, nil, err
		}
		if _, exists := rawConfig.Contexts[contextName]; !exists {
			return nil, nil, errors.New("context not found in kubeconfig")
		}
		rawConfig.CurrentContext = contextName
		config = clientcmd.NewDefaultClientConfig(rawConfig, &clientcmd.ConfigOverrides{})
	}
	restConfig, err := config.ClientConfig()
	if err != nil {
		return nil, nil, err
	}
	remoteClient, err := client.New(restConfig, client.Options{Scheme: scheme})
	if err != nil {
		return nil, nil, err
	}
	dynClient, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return nil, nil, err
	}
	return remoteClient, dynClient, nil
}

// ApplyRemoteResource applies the given remote object to the host cluster, creating or updating it as necessary, and starts a watcher if needed.
func ApplyRemoteResource(
	ctx context.Context,
	localClient client.Client,
	scheme *runtime.Scheme,
	options *ewbiv1alpha1.K8sOptions,
	remoteObj client.Object,
	emptyCheckObj client.Object,
	localName string,
	localNamespace string,
	group string,
	version string,
	plural string,
	fieldOwner string,
	logPrefix string,
) error {
	if options == nil || options.Namespace == "" {
		return errors.New("k8sOptions.namespace is required")
	}
	watcher, ok := watcherForResource(plural)
	if !ok {
		return fmt.Errorf("remote watcher for resource %q is not configured", plural)
	}
	log := ctrl.Log
	remoteNamespace := remoteObj.GetNamespace()
	remoteClient, dynClient, err := buildHostClient(ctx, options, localNamespace, localClient, scheme)
	if err != nil {
		log.Error(err, "Could not build remote Kubernetes client", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	key := types.NamespacedName{Name: remoteObj.GetName(), Namespace: remoteNamespace}
	isNewResource := false
	if err := remoteClient.Get(ctx, key, emptyCheckObj); err != nil {
		if apierrors.IsNotFound(err) {
			isNewResource = true
		} else {
			return err
		}
	}
	applyObject, err := runtime.DefaultUnstructuredConverter.ToUnstructured(remoteObj)
	if err != nil {
		return fmt.Errorf("convert remote resource to apply configuration: %w", err)
	}
	if err := remoteClient.Apply(ctx, client.ApplyConfigurationFromUnstructured(&unstructured.Unstructured{Object: applyObject}), client.ForceOwnership, client.FieldOwner(fieldOwner)); err != nil {
		log.Error(err, "Could not apply remote resource", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	remoteName := remoteObj.GetName()
	if isNewResource || !watcher.Has(remoteNamespace, remoteName, localName, plural) {
		if err := watcher.Start(ctx, dynClient, remoteNamespace, remoteName, localName, localNamespace, group, version, plural); err != nil {
			return fmt.Errorf("start remote resource watcher: %w", err)
		}
	}
	return nil
}

// GetRemoteResource retrieves the specified remote object from the host cluster using the provided K8sOptions.
func GetRemoteResource(
	ctx context.Context,
	localClient client.Client,
	scheme *runtime.Scheme,
	options *ewbiv1alpha1.K8sOptions,
	remoteObj client.Object,
	remoteName string,
	localName string,
	localNamespace string,
	logPrefix string,
) error {
	if options == nil || options.Namespace == "" {
		return errors.New("k8sOptions.namespace is required")
	}
	remoteClient, _, err := buildHostClient(ctx, options, localNamespace, localClient, scheme)
	if err != nil {
		ctrl.Log.Error(err, "Could not build remote Kubernetes client", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	key := types.NamespacedName{Name: remoteName, Namespace: options.Namespace}
	if err := remoteClient.Get(ctx, key, remoteObj); err != nil {
		ctrl.Log.Error(err, "Could not get remote resource", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	return nil
}

// AddRemoteAnnotation updates a single annotation on the remote resource.
func AddRemoteAnnotation(
	ctx context.Context,
	localClient client.Client,
	scheme *runtime.Scheme,
	options *ewbiv1alpha1.K8sOptions,
	remoteObj client.Object,
	localName string,
	localNamespace string,
	annotationKey string,
	annotationValue string,
	logPrefix string,
) error {
	if options == nil || options.Namespace == "" {
		err := errors.New("k8sOptions.namespace is required")
		ctrl.Log.Error(err, "Could not update remote resource annotation",
			"kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	remoteClient, _, err := buildHostClient(ctx, options, localNamespace, localClient, scheme)
	if err != nil {
		ctrl.Log.Error(err, "Could not build remote Kubernetes client for annotation update",
			"kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}

	remoteObj.SetNamespace(options.Namespace)
	key := types.NamespacedName{Name: remoteObj.GetName(), Namespace: options.Namespace}
	if err := remoteClient.Get(ctx, key, remoteObj); err != nil {
		ctrl.Log.Error(err, "Could not get remote resource for annotation update",
			"kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	if remoteObj.GetAnnotations()[annotationKey] == annotationValue {
		return nil
	}

	patchBase := remoteObj.DeepCopyObject().(client.Object)
	annotations := remoteObj.GetAnnotations()
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations[annotationKey] = annotationValue
	remoteObj.SetAnnotations(annotations)
	if err := remoteClient.Patch(ctx, remoteObj, client.MergeFrom(patchBase)); err != nil {
		ctrl.Log.Error(err, "Could not patch remote resource annotation",
			"kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	return nil
}

// StopRemoteFederationAgreementWatcher stops the watcher for a guest FederationAgreement.
func StopRemoteFederationAgreementWatcher(
	options *ewbiv1alpha1.K8sOptions,
	agreement *ewbiv1alpha1.FederationAgreement,
) (bool, error) {
	if options == nil || options.Namespace == "" {
		return false, errors.New("k8sOptions.namespace is required")
	}
	remoteName := agreement.Labels[ewbiv1alpha1.FederationAgreementIdLabel]
	if remoteName == "" {
		return false, fmt.Errorf("FederationAgreement %q has no remote resource ID label", agreement.Name)
	}
	return federationAgreementWatcher.Stop(
		options.Namespace, remoteName, agreement.Name, federationAgreementResource,
	), nil
}

// StartRemoteFederationAgreementWatcher starts the watcher for a guest FederationAgreement.
func StartRemoteFederationAgreementWatcher(
	ctx context.Context,
	localClient client.Client,
	scheme *runtime.Scheme,
	options *ewbiv1alpha1.K8sOptions,
	agreement *ewbiv1alpha1.FederationAgreement,
) error {
	if options == nil || options.Namespace == "" {
		return errors.New("k8sOptions.namespace is required")
	}
	remoteName := agreement.Labels[ewbiv1alpha1.FederationAgreementIdLabel]
	if remoteName == "" {
		return fmt.Errorf("FederationAgreement %q has no remote resource ID label", agreement.Name)
	}
	if federationAgreementWatcher.Has(options.Namespace, remoteName, agreement.Name, federationAgreementResource) {
		return nil
	}
	_, dynClient, err := buildHostClient(ctx, options, agreement.Namespace, localClient, scheme)
	if err != nil {
		ctrl.Log.Error(err, "Could not build remote client to restart FederationAgreement watcher",
			"name", agreement.Name, "namespace", agreement.Namespace)
		return err
	}
	if err := federationAgreementWatcher.Start(
		ctx, dynClient, options.Namespace, remoteName, agreement.Name, agreement.Namespace,
		ewbiv1alpha1.GroupVersion.Group, ewbiv1alpha1.GroupVersion.Version, federationAgreementResource,
	); err != nil {
		return fmt.Errorf("start remote FederationAgreement watcher: %w", err)
	}
	return nil
}

// DeleteRemoteResource removes the specified remote object from the host cluster using the provided K8sOptions and stops its watcher.
func DeleteRemoteResource(
	ctx context.Context,
	localClient client.Client,
	scheme *runtime.Scheme,
	options *ewbiv1alpha1.K8sOptions,
	remoteObj client.Object,
	remoteName string,
	localName string,
	localNamespace string,
	plural string,
	logPrefix string,
) error {
	if options == nil || options.Namespace == "" {
		return errors.New("k8sOptions.namespace is required")
	}
	watcher, ok := watcherForResource(plural)
	if !ok {
		return fmt.Errorf("remote watcher for resource %q is not configured", plural)
	}
	remoteClient, _, err := buildHostClient(ctx, options, localNamespace, localClient, scheme)
	if err != nil {
		ctrl.Log.Error(err, "Could not build remote Kubernetes client", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	remoteObj.SetName(remoteName)
	remoteObj.SetNamespace(options.Namespace)
	if err := remoteClient.Delete(ctx, remoteObj); err != nil && !apierrors.IsNotFound(err) {
		ctrl.Log.Error(err, "Could not delete remote resource", "kind", logPrefix, "name", localName, "namespace", localNamespace)
		return err
	}
	watcher.Stop(options.Namespace, remoteName, localName, plural)
	return nil
}
