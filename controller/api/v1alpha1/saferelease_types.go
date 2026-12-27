package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Phase is the current state of a release. See docs/design.md for the diagram.
// +kubebuilder:validation:Enum=Pending;Starting;Progressing;Paused;Promoting;RollingBack;Succeeded;RolledBack;Superseded;Failed
type Phase string

const (
	PhasePending     Phase = "Pending"     // waiting for its turn
	PhaseStarting    Phase = "Starting"    // canary pods are starting, no traffic yet
	PhaseProgressing Phase = "Progressing" // moving through the traffic steps
	PhasePaused      Phase = "Paused"      // Prometheus is unavailable
	PhasePromoting   Phase = "Promoting"   // the canary passed; stable is being updated
	PhaseRollingBack Phase = "RollingBack" // returning traffic to stable

	PhaseSucceeded  Phase = "Succeeded"
	PhaseRolledBack Phase = "RolledBack"
	PhaseSuperseded Phase = "Superseded" // replaced by a newer release
	PhaseFailed     Phase = "Failed"     // could not start, traffic never moved
)

// Finished reports whether the release will not change any more.
func (p Phase) Finished() bool {
	return p == PhaseSucceeded || p == PhaseRolledBack || p == PhaseSuperseded || p == PhaseFailed
}

// Step is one stage of the gradual traffic shift.
type Step struct {
	// Weight is the percentage of traffic sent to the new version.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	Weight int32 `json:"weight"`
	// Wait is the minimum time at this weight before moving on.
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('0s')",message="must not be negative"
	Wait metav1.Duration `json:"wait"`
}

// Method is how error rates are judged. Response time limits always apply.
// +kubebuilder:validation:Enum=FixedLimits;ErrorBudget;Statistical
type Method string

const (
	MethodFixedLimits Method = "FixedLimits"
	MethodErrorBudget Method = "ErrorBudget"
	MethodStatistical Method = "Statistical"
)

// Analysis says how the new version is compared with the current one.
type Analysis struct {
	// Method selects how error rates are judged. See docs/decisions.md.
	// +kubebuilder:default=FixedLimits
	// +optional
	Method Method `json:"method,omitempty"`
	// SLOPercent is the share of requests that must succeed. Used by ErrorBudget.
	// It is text because Kubernetes APIs avoid decimal numbers.
	// +kubebuilder:default="99.5"
	// +kubebuilder:validation:Pattern=`^[1-9]?[0-9](\.[0-9]{1,3})?$`
	// +optional
	SLOPercent string `json:"sloPercent,omitempty"`
	// MaxBurnRate is how many times too fast the error budget may be used. Used by ErrorBudget.
	// +kubebuilder:default=6
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxBurnRate int32 `json:"maxBurnRate,omitempty"`
	// FalseAlarmPercent is the accepted chance of rejecting a good release at one
	// traffic step, over all its checks. Used by Statistical.
	// +kubebuilder:default=5
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=50
	// +optional
	FalseAlarmPercent int32 `json:"falseAlarmPercent,omitempty"`
	// MaxErrorRatio is how many times the stable error rate is acceptable. Used by Statistical.
	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxErrorRatio int32 `json:"maxErrorRatio,omitempty"`
	// Window is how far back metrics are read. Both versions use the same window.
	// +kubebuilder:default="60s"
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('10s')",message="must be at least 10s"
	// +optional
	Window metav1.Duration `json:"window,omitzero"`
	// Interval is the time between checks.
	// +kubebuilder:default="10s"
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1s')",message="must be at least 1s"
	// +optional
	Interval metav1.Duration `json:"interval,omitzero"`
	// MinRequests is needed from each version before a decision is made.
	// +kubebuilder:default=100
	// +kubebuilder:validation:Minimum=1
	// +optional
	MinRequests int32 `json:"minRequests,omitempty"`
	// MaxErrorRatePercent is the absolute error limit.
	// +kubebuilder:default=5
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	MaxErrorRatePercent int32 `json:"maxErrorRatePercent"`
	// MaxErrorRateIncreasePoints is the limit above stable, in percentage points.
	// +kubebuilder:default=3
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	MaxErrorRateIncreasePoints int32 `json:"maxErrorRateIncreasePoints"`
	// MaxP95Ms is the absolute limit for the 95th percentile response time.
	// +kubebuilder:default=500
	// +kubebuilder:validation:Minimum=1
	// +optional
	MaxP95Ms int32 `json:"maxP95Ms,omitempty"`
	// MaxP95IncreasePercent is how much slower than stable the canary may be.
	// 50 means up to 1.5 times the stable p95.
	// +kubebuilder:default=50
	// +kubebuilder:validation:Minimum=0
	// +optional
	MaxP95IncreasePercent int32 `json:"maxP95IncreasePercent"`
	// FailureThreshold is how many checks in a row must fail before rollback.
	// +kubebuilder:default=2
	// +kubebuilder:validation:Minimum=1
	// +optional
	FailureThreshold int32 `json:"failureThreshold,omitempty"`
	// MaxRestarts is the number of canary container restarts that is tolerated.
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +optional
	MaxRestarts int32 `json:"maxRestarts"`
}

// Mirror copies read-only user requests to the new version before it serves
// anyone. Users always get the answer of the current version.
type Mirror struct {
	// Percent of the GET and HEAD requests that are copied. Requests that may
	// change data are never copied.
	// +kubebuilder:default=100
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	// +optional
	Percent int32 `json:"percent,omitempty"`
	// Wait is the minimum time to watch the copies before real traffic starts.
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('10s')",message="must be at least 10s"
	Wait metav1.Duration `json:"wait"`
}

// Timeouts limit how long a release may wait.
type Timeouts struct {
	// Startup limits how long new pods may take to become ready.
	// +kubebuilder:default="2m"
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1s')",message="must be at least 1s"
	// +optional
	Startup metav1.Duration `json:"startup,omitzero"`
	// InsufficientData limits how long to wait for enough requests.
	// +kubebuilder:default="5m"
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1s')",message="must be at least 1s"
	// +optional
	InsufficientData metav1.Duration `json:"insufficientData,omitzero"`
	// MetricsUnavailable limits how long to stay paused without Prometheus.
	// +kubebuilder:default="5m"
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1s')",message="must be at least 1s"
	// +optional
	MetricsUnavailable metav1.Duration `json:"metricsUnavailable,omitzero"`
}

// SecretRef names a Secret in the same namespace.
type SecretRef struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// SafeReleaseSpec is the release request. It cannot be changed after creation.
type SafeReleaseSpec struct {
	// AppName selects the Deployments and Services named <appName>-stable and <appName>-canary.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=50
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	AppName string `json:"appName"`
	// Image must be pinned by digest. Tags such as "latest" are rejected.
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^[^@\s]+@sha256:[a-f0-9]{64}$`
	Image string `json:"image"`
	// RouteName is the HTTPRoute that splits traffic between both Services.
	// +kubebuilder:validation:MinLength=1
	RouteName string `json:"routeName"`
	// +listType=atomic
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:XValidation:rule="self[size(self)-1].weight == 100",message="the last step must have weight 100"
	// +kubebuilder:validation:XValidation:rule="self.map(s, s.weight).isSorted() && self.all(s, self.exists_one(t, t.weight == s.weight))",message="step weights must increase"
	Steps []Step `json:"steps"`
	// Mirror tests the new version with copied requests first. Optional.
	// +optional
	Mirror *Mirror `json:"mirror,omitempty"`
	// +kubebuilder:default={}
	// +optional
	Analysis Analysis `json:"analysis,omitzero"`
	// +kubebuilder:default={}
	// +optional
	Timeouts Timeouts `json:"timeouts,omitzero"`
	// WebhookSecretRef names a Secret whose "url" key receives the outcome.
	// +optional
	WebhookSecretRef *SecretRef `json:"webhookSecretRef,omitempty"`
}

// VersionHealth is what was measured for one version.
type VersionHealth struct {
	Requests int64 `json:"requests"`
	// ErrorRatePercent is text because Kubernetes APIs avoid decimal numbers.
	ErrorRatePercent string `json:"errorRatePercent"`
	P95Ms            int64  `json:"p95Ms"`
}

// Decision is the result of one health check.
type Decision struct {
	Time   metav1.MicroTime `json:"time"`
	Result string           `json:"result"`
	Reason string           `json:"reason"`
	// +optional
	Canary *VersionHealth `json:"canary,omitempty"`
	// +optional
	Stable *VersionHealth `json:"stable,omitempty"`
}

// Notification records delivery of the webhook.
type Notification struct {
	Sent     bool  `json:"sent"`
	Attempts int32 `json:"attempts"`
	// +optional
	LastError string `json:"lastError,omitempty"`
}

// SafeReleaseStatus is the saved state. A restarted controller continues from it.
type SafeReleaseStatus struct {
	// +optional
	Phase Phase `json:"phase,omitempty"`
	// CurrentStep is the index in spec.steps, starting at 0.
	// +optional
	CurrentStep int32 `json:"currentStep"`
	// CanaryWeight is the traffic percentage the controller last applied.
	// +optional
	CanaryWeight int32 `json:"canaryWeight"`
	// StableImage is the version to return to.
	// +optional
	StableImage string `json:"stableImage,omitempty"`
	// +optional
	StartedAt *metav1.MicroTime `json:"startedAt,omitempty"`
	// PhaseStartedAt is when the current phase began.
	// +optional
	PhaseStartedAt *metav1.MicroTime `json:"phaseStartedAt,omitempty"`
	// MirrorStartedAt and MirrorFinishedAt are set if requests are copied first.
	// +optional
	MirrorStartedAt *metav1.MicroTime `json:"mirrorStartedAt,omitempty"`
	// +optional
	MirrorFinishedAt *metav1.MicroTime `json:"mirrorFinishedAt,omitempty"`
	// TrafficStartedAt is when the canary served its first users.
	// +optional
	TrafficStartedAt *metav1.MicroTime `json:"trafficStartedAt,omitempty"`
	// StepStartedAt is when traffic reached the current step.
	// +optional
	StepStartedAt *metav1.MicroTime `json:"stepStartedAt,omitempty"`
	// WaitingForDataSince is set while there are too few requests.
	// +optional
	WaitingForDataSince *metav1.MicroTime `json:"waitingForDataSince,omitempty"`
	// StepChecks counts the checks made at the current step.
	// +optional
	StepChecks int32 `json:"stepChecks,omitempty"`
	// +optional
	ConsecutiveFailures int32 `json:"consecutiveFailures,omitempty"`
	// +optional
	LastDecision *Decision `json:"lastDecision,omitempty"`
	// Reason explains a rollback or failure.
	// +optional
	Reason string `json:"reason,omitempty"`
	// Superseded is true when a newer release caused the rollback.
	// +optional
	Superseded bool `json:"superseded,omitempty"`
	// RollbackDecidedAt and TrafficRestoredAt measure rollback speed.
	// +optional
	RollbackDecidedAt *metav1.MicroTime `json:"rollbackDecidedAt,omitempty"`
	// +optional
	TrafficRestoredAt *metav1.MicroTime `json:"trafficRestoredAt,omitempty"`
	// +optional
	FinishedAt *metav1.MicroTime `json:"finishedAt,omitempty"`
	// +optional
	Notification *Notification `json:"notification,omitempty"`
}

// SafeRelease releases a new version gradually and rolls back if it is unhealthy.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=sr
// +kubebuilder:printcolumn:name="App",type=string,JSONPath=`.spec.appName`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Canary %",type=integer,JSONPath=`.status.canaryWeight`
// +kubebuilder:printcolumn:name="Last check",type=string,JSONPath=`.status.lastDecision.result`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.reason`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type SafeRelease struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec cannot be changed; create a new SafeRelease"
	Spec SafeReleaseSpec `json:"spec"`
	// +optional
	Status SafeReleaseStatus `json:"status,omitempty"`
}

// SafeReleaseList contains a list of SafeRelease.
// +kubebuilder:object:root=true
type SafeReleaseList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SafeRelease `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &SafeRelease{}, &SafeReleaseList{})
		return nil
	})
}
