package k8s

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LabelCronJobTriggerable opts a CronJob in to being listed and manually triggered from the sandbox-control UI.
const LabelCronJobTriggerable = "sandbox-control.nakatanakatana.app/triggerable"

// CronJobInfo summarizes a triggerable Kubernetes CronJob for the Web UI and API.
type CronJobInfo struct {
	Name               string     `json:"name"`
	Namespace          string     `json:"namespace"`
	Schedule           string     `json:"schedule"`
	TimeZone           string     `json:"time_zone,omitempty"`
	Suspend            bool       `json:"suspend"`
	ActiveCount        int        `json:"active_count"`
	LastScheduleTime   *time.Time `json:"last_schedule_time,omitempty"`
	LastSuccessfulTime *time.Time `json:"last_successful_time,omitempty"`
}

// ListTriggerableCronJobs lists CronJobs in namespace labeled with LabelCronJobTriggerable=true.
func (c *KubeClient) ListTriggerableCronJobs(ctx context.Context, namespace string) ([]CronJobInfo, error) {
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = c.namespace
	}
	list, err := c.core.BatchV1().CronJobs(ns).List(ctx, metav1.ListOptions{
		LabelSelector: LabelCronJobTriggerable + "=true",
	})
	if err != nil {
		return nil, fmt.Errorf("list triggerable cronjobs in %q: %w", ns, err)
	}
	out := make([]CronJobInfo, 0, len(list.Items))
	for _, cj := range list.Items {
		info := CronJobInfo{
			Name:        cj.Name,
			Namespace:   cj.Namespace,
			Schedule:    cj.Spec.Schedule,
			Suspend:     cj.Spec.Suspend != nil && *cj.Spec.Suspend,
			ActiveCount: len(cj.Status.Active),
		}
		if cj.Spec.TimeZone != nil {
			info.TimeZone = *cj.Spec.TimeZone
		}
		if cj.Status.LastScheduleTime != nil {
			t := cj.Status.LastScheduleTime.UTC()
			info.LastScheduleTime = &t
		}
		if cj.Status.LastSuccessfulTime != nil {
			t := cj.Status.LastSuccessfulTime.UTC()
			info.LastSuccessfulTime = &t
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// TriggerCronJob creates a one-shot Job from the named CronJob (equivalent to
// `kubectl create job --from=cronjob/<name>`). Only CronJobs labeled with
// LabelCronJobTriggerable=true may be triggered.
func (c *KubeClient) TriggerCronJob(ctx context.Context, namespace, name string) (string, error) {
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = c.namespace
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("cronjob name is required")
	}
	cj, err := c.core.BatchV1().CronJobs(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("get cronjob %s/%s: %w", ns, name, err)
	}
	if cj.Labels[LabelCronJobTriggerable] != "true" {
		return "", fmt.Errorf("cronjob %s/%s is not labeled %s=true", ns, name, LabelCronJobTriggerable)
	}

	annotations := make(map[string]string, len(cj.Spec.JobTemplate.Annotations)+1)
	for k, v := range cj.Spec.JobTemplate.Annotations {
		annotations[k] = v
	}
	annotations["cronjob.kubernetes.io/instantiate"] = "manual"

	labels := make(map[string]string, len(cj.Spec.JobTemplate.Labels))
	for k, v := range cj.Spec.JobTemplate.Labels {
		labels[k] = v
	}

	prefix := cj.Name
	if len(prefix) > 48 {
		prefix = prefix[:48]
	}
	isController := true
	blockOwnerDeletion := true
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: prefix + "-manual-",
			Namespace:    cj.Namespace,
			Labels:       labels,
			Annotations:  annotations,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion:         "batch/v1",
				Kind:               "CronJob",
				Name:               cj.Name,
				UID:                cj.UID,
				Controller:         &isController,
				BlockOwnerDeletion: &blockOwnerDeletion,
			}},
		},
		Spec: *cj.Spec.JobTemplate.Spec.DeepCopy(),
	}

	created, err := c.core.BatchV1().Jobs(cj.Namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return "", fmt.Errorf("create manual job from cronjob %s/%s: %w", ns, name, err)
	}
	return created.Name, nil
}
