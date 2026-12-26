package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	rtaccv1alpha1 "github.com/SNU-RTOS/RTACC/api/v1alpha1"
)

var _ = Describe("RealtimeTaskChain Controller", func() {
	const name = "test-rttc"
	ctx := context.Background()
	key := types.NamespacedName{Name: name, Namespace: "default"}
	AfterEach(func() {
		obj := &rtaccv1alpha1.RealtimeTaskChain{}
		if err := k8sClient.Get(ctx, key, obj); err == nil {
			Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
		}
	})
	It("creates a Recreate Deployment with framework metadata", func() {
		ts := &rtaccv1alpha1.RealtimeTaskChain{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"}, Spec: rtaccv1alpha1.RealtimeTaskChainSpec{Tasks: []rtaccv1alpha1.RealtimeTaskSpec{{Name: "sensor", Image: "example.invalid/sensor:v1", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10000, WCETUs: 1000, DeadlineUs: 10000}}}}}
		Expect(k8sClient.Create(ctx, ts)).To(Succeed())
		r := &RTTCReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())
		_, err = r.Reconcile(ctx, reconcile.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())
		dep := &appsv1.Deployment{}
		err = k8sClient.Get(ctx, types.NamespacedName{Namespace: "default", Name: "test-rttc-sensor"}, dep)
		Expect(err).NotTo(HaveOccurred())
		Expect(dep.Spec.Strategy.Type).To(Equal(appsv1.RecreateDeploymentStrategyType))
		Expect(dep.Spec.Template.Labels[rtaccv1alpha1.ManagedLabel]).To(Equal("true"))
		Expect(dep.Spec.Template.Spec.Containers).To(HaveLen(1))
		Expect(dep.Spec.Template.Spec.Containers[0].Resources.Limits).To(HaveKey(corev1.ResourceName(rtaccv1alpha1.InterestResource)))
	})
	It("rejects a non-implicit deadline at the API", func() {
		bad := &rtaccv1alpha1.RealtimeTaskChain{ObjectMeta: metav1.ObjectMeta{Name: "bad", Namespace: "default"}, Spec: rtaccv1alpha1.RealtimeTaskChainSpec{Tasks: []rtaccv1alpha1.RealtimeTaskSpec{{Name: "sensor", Image: "i", Timing: rtaccv1alpha1.TaskTiming{PeriodUs: 10000, WCETUs: 1, DeadlineUs: 9000}}}}}
		err := k8sClient.Create(ctx, bad)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue())
	})
})
