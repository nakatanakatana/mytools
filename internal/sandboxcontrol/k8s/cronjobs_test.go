package k8s

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

func TestCronJobs_ListAndManualTrigger(t *testing.T) {
	tz := "Asia/Tokyo"
	kube := k8sfake.NewClientset(
		&batchv1.CronJob{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "renovate-review-poller",
				Namespace: "agent-sandbox-system",
				UID:       types.UID("cj-uid-1"),
				Labels:    map[string]string{LabelCronJobTriggerable: "true"},
			},
			Spec: batchv1.CronJobSpec{
				Schedule: "*/15 * * * *",
				TimeZone: &tz,
				JobTemplate: batchv1.JobTemplateSpec{
					Spec: batchv1.JobSpec{
						Template: corev1.PodTemplateSpec{
							Spec: corev1.PodSpec{
								RestartPolicy: corev1.RestartPolicyNever,
								Containers:    []corev1.Container{{Name: "trigger", Image: "example:1"}},
							},
						},
					},
				},
			},
		},
		&batchv1.CronJob{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "internal-unlabeled",
				Namespace: "agent-sandbox-system",
			},
			Spec: batchv1.CronJobSpec{Schedule: "0 * * * *"},
		},
	)

	cli := &KubeClient{core: kube, namespace: "sandbox"}

	list, err := cli.ListTriggerableCronJobs(t.Context(), "agent-sandbox-system")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "renovate-review-poller", list[0].Name)
	assert.Equal(t, "*/15 * * * *", list[0].Schedule)
	assert.Equal(t, "Asia/Tokyo", list[0].TimeZone)

	// Triggering unlabeled CronJob is refused.
	_, err = cli.TriggerCronJob(t.Context(), "agent-sandbox-system", "internal-unlabeled")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not labeled")

	// Triggering labeled CronJob creates a batch/v1 Job with manual annotation and ownerRef.
	_, err = cli.TriggerCronJob(t.Context(), "agent-sandbox-system", "renovate-review-poller")
	require.NoError(t, err)

	jobs, err := kube.BatchV1().Jobs("agent-sandbox-system").List(t.Context(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, jobs.Items, 1)
	assert.Equal(t, "manual", jobs.Items[0].Annotations["cronjob.kubernetes.io/instantiate"])
	assert.Equal(t, "renovate-review-poller-manual-", jobs.Items[0].GenerateName)
	require.Len(t, jobs.Items[0].OwnerReferences, 1)
	assert.Equal(t, "renovate-review-poller", jobs.Items[0].OwnerReferences[0].Name)
}
