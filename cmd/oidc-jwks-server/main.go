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

package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/neonephos-katalis/opg-ewbi-agreement-exchanger/internal/oidc"
)

func main() {
	var (
		listenAddr     string
		publicBaseURL  string
		syncMemberID   string
		syncInterval   time.Duration
		kubeContext    string
		issuerOverride string
	)

	flag.StringVar(&listenAddr, "listen-addr", ":8888", "HTTP listen address for the Agreement Exchanger OIDC JWKS server")
	flag.StringVar(&publicBaseURL, "public-base-url", "", "Public base URL advertised in jwks_uri (defaults to request Host)")
	flag.StringVar(&syncMemberID, "sync-member-id", "", "Optional: if set, periodically syncs local cluster /openid/v1/jwks into this memberId")
	flag.DurationVar(&syncInterval, "sync-interval", oidc.DefaultSyncInterval, "Polling interval for guest JWKS key rotation sync")
	flag.StringVar(&kubeContext, "kube-context", "", "Optional kubeconfig context to read /openid/v1/jwks from (defaults to in-cluster or current context)")
	flag.StringVar(&issuerOverride, "issuer-override", "", "Optional override for cluster OIDC issuer when syncing")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store := oidc.NewMemberOIDCStore()
	handler := oidc.NewHandler(store, publicBaseURL)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	if syncMemberID != "" {
		restCfg, err := loadKubeConfig(kubeContext)
		if err != nil {
			log.Fatalf("failed to load kubeconfig for JWKS sync: %v", err)
		}
		clientset, err := kubernetes.NewForConfig(restCfg)
		if err != nil {
			log.Fatalf("failed to create kubernetes clientset: %v", err)
		}

		// Sync against our own local HTTP endpoint once server starts.
		localURL := "http://127.0.0.1" + listenAddr
		if len(listenAddr) > 0 && listenAddr[0] != ':' {
			localURL = "http://" + listenAddr
		}
		syncer := &oidc.JWKSSyncer{
			MemberID:     syncMemberID,
			ExchangerURL: localURL,
			Fetcher: &oidc.KubeJWKSFetcher{
				RESTClient:     clientset.Discovery().RESTClient(),
				IssuerOverride: issuerOverride,
			},
			Interval: syncInterval,
		}
		go func() {
			// Wait briefly for HTTP listener to bind.
			time.Sleep(300 * time.Millisecond)
			syncer.Run(ctx, func(err error) {
				log.Printf("[jwks-sync] error syncing member %q: %v", syncMemberID, err)
			})
		}()
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("Agreement Exchanger OIDC JWKS server listening on %s (publicBaseURL=%q)", listenAddr, publicBaseURL)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func loadKubeConfig(kubeContext string) (*rest.Config, error) {
	if kubeContext == "" {
		if cfg, err := rest.InClusterConfig(); err == nil {
			return cfg, nil
		}
	}
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	overrides := &clientcmd.ConfigOverrides{}
	if kubeContext != "" {
		overrides.CurrentContext = kubeContext
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides).ClientConfig()
}
