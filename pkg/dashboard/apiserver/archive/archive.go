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

package archive

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
	"gorm.io/gorm"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/chaos-mesh/chaos-mesh/api/v1alpha1"
	"github.com/chaos-mesh/chaos-mesh/pkg/clientpool"
	config "github.com/chaos-mesh/chaos-mesh/pkg/config"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/types"
	u "github.com/chaos-mesh/chaos-mesh/pkg/dashboard/apiserver/utils"
	"github.com/chaos-mesh/chaos-mesh/pkg/dashboard/core"
)

// Service defines a handler service for archives.
type Service struct {
	experimentStore core.ExperimentStore
	scheduleStore   core.ScheduleStore
	eventStore      core.EventStore
	workflowStore   core.WorkflowStore
	conf            *config.ChaosDashboardConfig
}

func NewService(
	experimentStore core.ExperimentStore,
	scheduleStore core.ScheduleStore,
	eventStore core.EventStore,
	workflowStore core.WorkflowStore,
	conf *config.ChaosDashboardConfig,
) *Service {
	return &Service{
		experimentStore: experimentStore,
		scheduleStore:   scheduleStore,
		eventStore:      eventStore,
		workflowStore:   workflowStore,
		conf:            conf,
	}
}

// Register archives RouterGroup.
func Register(r *gin.RouterGroup, s *Service) {
	archives := r.Group("/archives")
	authenticate := u.AuthenticateRecordRead(s.conf)
	archives.GET("/:uid", authenticate, s.get)
	archives.DELETE("/:uid", s.delete)

	deletes := archives.Group("", func(c *gin.Context) {
		u.AuthMiddleware(c, s.conf)
	})
	archives.GET("", s.list)
	deletes.DELETE("", s.batchDelete)

	archives.GET("/schedules", s.listSchedule)
	archives.GET("/schedules/:uid", authenticate, s.detailSchedule)
	deletes.DELETE("/schedules/:uid", s.deleteSchedule)
	deletes.DELETE("/schedules", s.batchDeleteSchedule)

	archives.GET("/workflows", s.listWorkflow)
	archives.GET("/workflows/:uid", authenticate, s.detailWorkflow)
	deletes.DELETE("/workflows/:uid", s.deleteWorkflow)
	deletes.DELETE("/workflows", s.batchDeleteWorkflow)
}

// @Summary Get archived chaos experiments.
// @Description Get archived chaos experiments.
// @Tags archives
// @Produce json
// @Param namespace query string false "namespace"
// @Param name query string false "name"
// @Param kind query string false "kind" Enums(PodChaos, IOChaos, NetworkChaos, TimeChaos, KernelChaos, StressChaos)
// @Success 200 {array} types.Archive
// @Router /archives [get]
// @Failure 500 {object} u.APIError
func (s *Service) list(c *gin.Context) {
	kind := c.Query("kind")
	name := c.Query("name")
	ns := c.Query("namespace")
	if len(ns) == 0 && !s.conf.ClusterScoped &&
		len(s.conf.TargetNamespace) != 0 {
		ns = s.conf.TargetNamespace
	}

	kinds := u.ExperimentKinds
	if _, ok := v1alpha1.AllKinds()[kind]; ok {
		kinds = []string{kind}
	}
	allowed, ok := u.AuthorizeList(c, ns, kinds)
	if !ok {
		return
	}
	metas, err := s.experimentStore.ListMeta(c.Request.Context(), kind, ns, name, true, allowed...)
	if err != nil {
		u.SetAPIError(c, u.ErrInternalServer.NewWithNoMessage())
		return
	}

	archives := make([]types.Archive, 0)

	for _, meta := range metas {
		archives = append(archives, types.Archive{
			UID:       meta.UID,
			Kind:      meta.Kind,
			Namespace: meta.Namespace,
			Name:      meta.Name,
			Created:   meta.StartTime.Format(time.RFC3339),
		})
	}

	c.JSON(http.StatusOK, archives)
}

func (s *Service) inExperimentScope(c *gin.Context, exp *core.Experiment) bool {
	if !exp.Archived {
		return false
	}
	if !s.conf.ClusterScoped && s.conf.TargetNamespace != "" && exp.Namespace != s.conf.TargetNamespace {
		return false
	}
	ns := c.Query("namespace")
	return ns == "" || ns == exp.Namespace
}

func (s *Service) experimentForDelete(c *gin.Context) *core.Experiment {
	client, err := clientpool.ExtractTokenAndGetAuthClient(c.Request.Header)
	if err != nil {
		u.SetAPIError(c, u.ErrBadRequest.WrapWithNoMessage(err))
		return nil
	}
	ctx := c.Request.Context()
	// A successful review authenticates the token even if the caller lacks
	// cluster-wide access. Reuse the decision only for the exact namespace.
	ns := c.Query("namespace")
	if ns == "" && !s.conf.ClusterScoped {
		ns = s.conf.TargetNamespace
	}
	var allowed bool
	if s.conf.SecurityMode {
		allowed, err = u.ReviewNamespaceAccess(ctx, client, ns, "patch")
		if apierrors.IsUnauthorized(err) {
			u.SetAPIError(c, u.ErrBadRequest.New("invalid token"))
			return nil
		}
		if err != nil {
			u.SetAPImachineryError(c, err)
			return nil
		}
	}

	exp, err := s.experimentStore.FindByUID(ctx, c.Param("uid"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return nil
	}
	if err == nil && s.inExperimentScope(c, exp) {
		if !s.conf.SecurityMode || ns != exp.Namespace {
			allowed, err = u.ReviewNamespaceAccess(ctx, client, exp.Namespace, "patch")
			if err != nil {
				u.SetAPImachineryError(c, err)
				return nil
			}
		}
		if allowed {
			return exp
		}
		readable, err := u.ReviewNamespaceAccess(ctx, client, exp.Namespace, "list")
		if err != nil {
			u.SetAPImachineryError(c, err)
			return nil
		}
		if readable {
			u.SetAPIError(c, u.ErrNoNamespacePrivilege.New("can't patch resource in this namespace"))
			return nil
		}
	}
	// Use the same response (including full_text) for missing and hidden archives.
	u.SetAPIError(c, u.ErrNotFound.New("Archived experiment not found"))
	return nil
}

// @Summary Get an archived chaos experiment.
// @Description Get the archived chaos experiment's detail by uid.
// @Tags archives
// @Produce json
// @Param uid path string true "the archive uid"
// @Success 200 {object} types.ArchiveDetail
// @Failure 404 {object} u.APIError
// @Failure 500 {object} u.APIError
// @Router /archives/{uid} [get]
func (s *Service) get(c *gin.Context) {
	exp, err := s.experimentStore.FindByUID(c.Request.Context(), c.Param("uid"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err != nil || !u.CanGetRecord(c, s.conf, exp.Namespace, exp.Kind, exp.Name) {
		if !c.IsAborted() {
			u.SetAPIError(c, u.ErrNotFound.New("Archived experiment not found"))
		}
		return
	}

	chaosKind, ok := v1alpha1.AllKinds()[exp.Kind]
	if !ok {
		u.SetAPIError(c, u.ErrInternalServer.New("Archived experiment kind %s is not supported", exp.Kind))
		return
	}
	chaos := chaosKind.SpawnObject()
	if strings.TrimSpace(exp.Experiment) == "null" {
		u.SetAPIError(c, u.ErrInternalServer.New("Archived experiment snapshot cannot be null"))
		return
	}
	if err := json.Unmarshal([]byte(exp.Experiment), chaos); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}

	c.JSON(http.StatusOK, &types.ArchiveDetail{
		TargetRecords: types.ProjectExperimentTargetRecords(chaos.(v1alpha1.InnerObject).GetStatus()),
		UID:           exp.UID,
		Kind:          exp.Kind,
		Name:          exp.Name,
		Namespace:     exp.Namespace,
		Created:       exp.StartTime.Format(time.RFC3339),
		KubeObject: core.KubeObjectDesc{
			TypeMeta: metav1.TypeMeta{
				APIVersion: reflect.ValueOf(chaos).Elem().FieldByName("APIVersion").String(),
				Kind:       reflect.ValueOf(chaos).Elem().FieldByName("Kind").String(),
			},
			Meta: core.KubeObjectMeta{
				Namespace:   reflect.ValueOf(chaos).Elem().FieldByName("Namespace").String(),
				Name:        reflect.ValueOf(chaos).Elem().FieldByName("Name").String(),
				Labels:      reflect.ValueOf(chaos).Elem().FieldByName("Labels").Interface().(map[string]string),
				Annotations: reflect.ValueOf(chaos).Elem().FieldByName("Annotations").Interface().(map[string]string),
			},
			Spec: reflect.ValueOf(chaos).Elem().FieldByName("Spec").Interface(),
		},
	})
}

// @Summary Delete the specified archived experiment.
// @Description Delete the specified archived experiment.
// @Tags archives
// @Produce json
// @Param uid path string true "uid"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives/{uid} [delete]
func (s *Service) delete(c *gin.Context) {
	exp := s.experimentForDelete(c)
	if exp == nil {
		return
	}

	if err := s.eventStore.DeleteByUID(c.Request.Context(), exp.UID); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err := s.experimentStore.Delete(c.Request.Context(), exp); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	c.JSON(http.StatusOK, u.ResponseSuccess)
}

// @Summary Delete the specified archived experiment.
// @Description Delete the specified archived experiment.
// @Tags archives
// @Produce json
// @Param uids query string true "uids"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives [delete]
func (s *Service) batchDelete(c *gin.Context) {
	var (
		err      error
		uidSlice []string
	)

	uids := c.Query("uids")
	if uids == "" {
		u.SetAPIError(c, u.ErrBadRequest.New("uids cannot be empty"))
		return
	}
	for uid := range strings.SplitSeq(uids, ",") {
		record, err := s.experimentStore.FindByUID(c.Request.Context(), uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
			return
		}
		// Skip out-of-scope archives just like missing ones to avoid disclosing their existence.
		if !s.inExperimentScope(c, record) {
			continue
		}
		uidSlice = append(uidSlice, record.UID)
	}
	if len(uidSlice) == 0 {
		c.JSON(http.StatusOK, u.ResponseSuccess)
		return
	}

	if err = s.eventStore.DeleteByUIDList(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.experimentStore.DeleteByUIDs(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}

	c.JSON(http.StatusOK, u.ResponseSuccess)
}

// @Summary Get archived schedule experiments.
// @Description Get archived schedule experiments.
// @Tags archives
// @Produce json
// @Param namespace query string false "namespace"
// @Param name query string false "name"
// @Success 200 {array} types.Archive
// @Router /archives/schedules [get]
// @Failure 500 {object} u.APIError
func (s *Service) listSchedule(c *gin.Context) {
	name := c.Query("name")
	ns := c.Query("namespace")
	if ns == "" && !s.conf.ClusterScoped {
		ns = s.conf.TargetNamespace
	}

	if _, ok := u.AuthorizeList(c, ns, []string{v1alpha1.KindSchedule}); !ok {
		return
	}
	metas, err := s.scheduleStore.ListMeta(c.Request.Context(), ns, name, true)
	if err != nil {
		u.SetAPIError(c, u.ErrInternalServer.NewWithNoMessage())
		return
	}

	archives := make([]types.Archive, 0)

	for _, meta := range metas {
		archives = append(archives, types.Archive{
			UID:       meta.UID,
			Kind:      meta.Kind,
			Namespace: meta.Namespace,
			Name:      meta.Name,
			Created:   meta.StartTime.Format(time.RFC3339),
		})
	}

	c.JSON(http.StatusOK, archives)
}

// @Summary Get the detail of an archived schedule experiment.
// @Description Get the detail of an archived schedule experiment.
// @Tags archives
// @Produce json
// @Param uid path string true "uid"
// @Success 200 {object} types.ArchiveDetail
// @Failure 500 {object} u.APIError
// @Router /archives/schedules/{uid} [get]
func (s *Service) detailSchedule(c *gin.Context) {
	var (
		err    error
		detail types.ArchiveDetail
	)
	uid := c.Param("uid")

	if uid == "" {
		u.SetAPIError(c, u.ErrBadRequest.New("uid cannot be empty"))
		return
	}

	exp, err := s.scheduleStore.FindByUID(c.Request.Context(), uid)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			u.SetAPIError(c, u.ErrNotFound.New("the archived schedule is not found"))
		} else {
			u.SetAPIError(c, u.ErrInternalServer.NewWithNoMessage())
		}
		return
	}

	if !u.CanGetRecord(c, s.conf, exp.Namespace, v1alpha1.KindSchedule, exp.Name) {
		if !c.IsAborted() {
			u.SetAPIError(c, u.ErrNotFound.New("the archived schedule is not found"))
		}
		return
	}
	sch := &v1alpha1.Schedule{}
	if err := json.Unmarshal([]byte(exp.Schedule), &sch); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if sch == nil {
		u.SetAPIError(c, u.ErrInternalServer.New("Archived schedule snapshot cannot be null"))
		return
	}

	detail = types.ArchiveDetail{
		UID:       exp.UID,
		Kind:      exp.Kind,
		Name:      exp.Name,
		Namespace: exp.Namespace,
		Created:   exp.StartTime.Format(time.RFC3339),
		KubeObject: core.KubeObjectDesc{
			TypeMeta: metav1.TypeMeta{
				APIVersion: sch.APIVersion,
				Kind:       sch.Kind,
			},
			Meta: core.KubeObjectMeta{
				Name:        sch.Name,
				Namespace:   sch.Namespace,
				Labels:      sch.Labels,
				Annotations: sch.Annotations,
			},
			Spec: sch.Spec,
		},
	}

	c.JSON(http.StatusOK, detail)
}

// @Summary Delete the specified archived schedule.
// @Description Delete the specified archived schedule.
// @Tags archives
// @Produce json
// @Param uid path string true "uid"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives/schedules/{uid} [delete]
func (s *Service) deleteSchedule(c *gin.Context) {
	var (
		err error
		exp *core.Schedule
	)

	uid := c.Param("uid")

	if exp, err = s.scheduleStore.FindByUID(c.Request.Context(), uid); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			u.SetAPIError(c, u.ErrNotFound.New("the archived schedule is not found"))
		} else {
			u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		}
		return
	}

	if err = s.eventStore.DeleteByUID(c.Request.Context(), exp.UID); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.scheduleStore.Delete(c.Request.Context(), exp); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	c.JSON(http.StatusOK, u.ResponseSuccess)
}

// @Summary Delete the specified archived schedule.
// @Description Delete the specified archived schedule.
// @Tags archives
// @Produce json
// @Param uids query string true "uids"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives/schedules [delete]
func (s *Service) batchDeleteSchedule(c *gin.Context) {
	var (
		err      error
		uidSlice []string
	)

	uids := c.Query("uids")
	if uids == "" {
		u.SetAPIError(c, u.ErrBadRequest.New("uids cannot be empty"))
		return
	}
	for uid := range strings.SplitSeq(uids, ",") {
		record, err := s.scheduleStore.FindByUID(c.Request.Context(), uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
			return
		}
		uidSlice = append(uidSlice, record.UID)
	}
	if len(uidSlice) == 0 {
		c.JSON(http.StatusOK, u.ResponseSuccess)
		return
	}

	if err = s.eventStore.DeleteByUIDList(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.scheduleStore.DeleteByUIDs(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}

	c.JSON(http.StatusOK, u.ResponseSuccess)
}

// @Summary Get archived workflow.
// @Description Get archived workflow.
// @Tags archives
// @Produce json
// @Param namespace query string false "namespace"
// @Param name query string false "name"
// @Success 200 {array} types.Archive
// @Router /archives/workflows [get]
// @Failure 500 {object} u.APIError
func (s *Service) listWorkflow(c *gin.Context) {
	name := c.Query("name")
	ns := c.Query("namespace")
	if ns == "" && !s.conf.ClusterScoped {
		ns = s.conf.TargetNamespace
	}

	if _, ok := u.AuthorizeList(c, ns, []string{v1alpha1.KindWorkflow}); !ok {
		return
	}
	metas, err := s.workflowStore.ListMeta(c.Request.Context(), ns, name, true)
	if err != nil {
		u.SetAPIError(c, u.ErrInternalServer.NewWithNoMessage())
		return
	}

	archives := make([]types.Archive, 0)

	for _, meta := range metas {
		archives = append(archives, types.Archive{
			UID:       meta.UID,
			Kind:      v1alpha1.KindWorkflow,
			Namespace: meta.Namespace,
			Name:      meta.Name,
			Created:   meta.CreatedAt.Format(time.RFC3339),
		})
	}

	c.JSON(http.StatusOK, archives)
}

// @Summary Get the detail of an archived workflow.
// @Description Get the detail of an archived workflow.
// @Tags archives
// @Produce json
// @Param uid path string true "uid"
// @Success 200 {object} types.ArchiveDetail
// @Failure 500 {object} u.APIError
// @Router /archives/workflows/{uid} [get]
func (s *Service) detailWorkflow(c *gin.Context) {
	var (
		err    error
		detail types.ArchiveDetail
	)
	uid := c.Param("uid")

	if uid == "" {
		u.SetAPIError(c, u.ErrBadRequest.New("uid cannot be empty"))
		return
	}

	meta, err := s.workflowStore.FindByUID(c.Request.Context(), uid)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			u.SetAPIError(c, u.ErrNotFound.New("the archived workflow is not found"))
		} else {
			u.SetAPIError(c, u.ErrInternalServer.NewWithNoMessage())
		}
		return
	}

	if !u.CanGetRecord(c, s.conf, meta.Namespace, v1alpha1.KindWorkflow, meta.Name) {
		if !c.IsAborted() {
			u.SetAPIError(c, u.ErrNotFound.New("the archived workflow is not found"))
		}
		return
	}
	workflow := &v1alpha1.Workflow{}
	if err := json.Unmarshal([]byte(meta.Workflow), &workflow); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if workflow == nil {
		u.SetAPIError(c, u.ErrInternalServer.New("Archived workflow snapshot cannot be null"))
		return
	}

	detail = types.ArchiveDetail{
		UID:       meta.UID,
		Kind:      v1alpha1.KindWorkflow,
		Name:      meta.Name,
		Namespace: meta.Namespace,
		Created:   meta.CreatedAt.Format(time.RFC3339),
		KubeObject: core.KubeObjectDesc{
			TypeMeta: metav1.TypeMeta{
				APIVersion: workflow.APIVersion,
				Kind:       workflow.Kind,
			},
			Meta: core.KubeObjectMeta{
				Name:        workflow.Name,
				Namespace:   workflow.Namespace,
				Labels:      workflow.Labels,
				Annotations: workflow.Annotations,
			},
			Spec: workflow.Spec,
		},
	}

	c.JSON(http.StatusOK, detail)
}

// @Summary Delete the specified archived workflow.
// @Description Delete the specified archived workflow.
// @Tags archives
// @Produce json
// @Param uid path string true "uid"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives/workflows/{uid} [delete]
func (s *Service) deleteWorkflow(c *gin.Context) {
	uid := c.Param("uid")

	record, err := s.workflowStore.FindByUID(c.Request.Context(), uid)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusOK, u.ResponseSuccess)
		return
	}
	if err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.eventStore.DeleteByUID(c.Request.Context(), record.UID); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.workflowStore.DeleteByUID(c.Request.Context(), record.UID); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	c.JSON(http.StatusOK, u.ResponseSuccess)
}

// @Summary Delete the specified archived workflows.
// @Description Delete the specified archived workflows.
// @Tags archives
// @Produce json
// @Param uids query string true "uids"
// @Success 200 {object} u.Response
// @Failure 500 {object} u.APIError
// @Router /archives/workflows [delete]
func (s *Service) batchDeleteWorkflow(c *gin.Context) {
	var (
		err      error
		uidSlice []string
	)

	uids := c.Query("uids")
	if uids == "" {
		u.SetAPIError(c, u.ErrBadRequest.New("uids cannot be empty"))
		return
	}
	for uid := range strings.SplitSeq(uids, ",") {
		record, err := s.workflowStore.FindByUID(c.Request.Context(), uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
			return
		}
		uidSlice = append(uidSlice, record.UID)
	}
	if len(uidSlice) == 0 {
		c.JSON(http.StatusOK, u.ResponseSuccess)
		return
	}

	if err = s.eventStore.DeleteByUIDList(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}
	if err = s.workflowStore.DeleteByUIDs(c.Request.Context(), uidSlice); err != nil {
		u.SetAPIError(c, u.ErrInternalServer.WrapWithNoMessage(err))
		return
	}

	c.JSON(http.StatusOK, u.ResponseSuccess)
}
