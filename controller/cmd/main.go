package main

import (
	"flag"
	"net/http"
	"os"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"safeship.dev/controller/api/v1alpha1"
	"safeship.dev/controller/internal/controller"
	"safeship.dev/controller/internal/metrics"
)

func main() {
	var namespace, prometheusURL, metricsAddr, probeAddr string
	var leaderElect bool
	flag.StringVar(&namespace, "namespace", "", "The only namespace to manage. Required.")
	flag.StringVar(&prometheusURL, "prometheus-url", "", "Prometheus address, such as http://prometheus:9090. Required.")
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "Address of the metrics endpoint.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "Address of the health endpoint.")
	flag.BoolVar(&leaderElect, "leader-elect", false, "Allow only one active controller.")
	flag.Parse()

	ctrl.SetLogger(zap.New())
	log := ctrl.Log.WithName("setup")
	if namespace == "" || prometheusURL == "" {
		log.Info("Both --namespace and --prometheus-url are required")
		os.Exit(2)
	}
	if err := run(namespace, prometheusURL, metricsAddr, probeAddr, leaderElect); err != nil {
		log.Error(err, "The controller stopped")
		os.Exit(1)
	}
}

func run(namespace, prometheusURL, metricsAddr, probeAddr string, leaderElect bool) error {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(gatewayv1.Install(scheme))
	utilruntime.Must(v1alpha1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: scheme,
		// Watching one namespace means that a namespaced Role is enough.
		Cache:                         cache.Options{DefaultNamespaces: map[string]cache.Config{namespace: {}}},
		Metrics:                       metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress:        probeAddr,
		LeaderElection:                leaderElect,
		LeaderElectionID:              "safeship.dev",
		LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		return err
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}
	if err := (&controller.SafeReleaseReconciler{
		Client:   mgr.GetClient(),
		Secrets:  mgr.GetAPIReader(),
		Metrics:  metrics.Prometheus{URL: prometheusURL, HTTP: httpClient},
		HTTP:     httpClient,
		Recorder: mgr.GetEventRecorder("safeship"),
		Now:      time.Now,
	}).SetupWithManager(mgr); err != nil {
		return err
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return err
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		return err
	}
	return mgr.Start(ctrl.SetupSignalHandler())
}
