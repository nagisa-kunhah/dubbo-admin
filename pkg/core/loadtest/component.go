/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package loadtest

import (
	"fmt"
	"math"
	"reflect"

	"github.com/apache/dubbo-admin/pkg/common/bizerror"
	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
	storecfg "github.com/apache/dubbo-admin/pkg/config/store"
	"github.com/apache/dubbo-admin/pkg/core/logger"
	"github.com/apache/dubbo-admin/pkg/core/manager"
	"github.com/apache/dubbo-admin/pkg/core/runtime"
	"github.com/apache/dubbo-admin/pkg/store/dbcommon"
)

const ComponentType runtime.ComponentType = "load test"

func init() {
	runtime.RegisterComponent(&component{})
}

// Component exposes the in-process load test Manager to Console and other runtime consumers.
type Component interface {
	runtime.GracefulComponent
	Manager() *Manager
}

type component struct {
	manager *Manager
}

var _ Component = (*component)(nil)

func (c *component) Type() runtime.ComponentType {
	return ComponentType
}

func (c *component) Order() int {
	return math.MaxInt - 6
}

func (c *component) RequiredDependencies() []runtime.ComponentType {
	return []runtime.ComponentType{
		runtime.ResourceStore,
		runtime.ResourceManager,
	}
}

func (c *component) Init(ctx runtime.BuilderContext) error {
	cfg := ctx.Config().LoadTest
	if cfg == nil {
		cfg = loadtestcfg.Default()
	}

	rmComp, err := ctx.GetActivatedComponent(runtime.ResourceManager)
	if err != nil {
		return err
	}
	rmProvider, ok := rmComp.(manager.ResourceManagerComponent)
	if !ok {
		return bizerror.NewAssertionError("manager.ResourceManagerComponent", reflect.TypeOf(rmComp).Name())
	}

	var taskStore Store
	storeType := ctx.Config().Store.Type
	if storeType == storecfg.MySQL || storeType == storecfg.Postgres {
		db := dbcommon.GetGlobalDB(storeType)
		if db == nil {
			return fmt.Errorf("loadtest: no global database connection found for store type %s", storeType)
		}
		gormStore, err := NewGormStore(db)
		if err != nil {
			return err
		}
		taskStore = gormStore
		logger.Infof("LoadTest using persistent %s store", storeType)
	} else {
		taskStore = NewMemoryStore()
		logger.Warnf("LoadTest using in-memory store (store.type=%s); tasks and reports will not persist across restarts", storeType)
	}

	registry := NewEngineRegistry()
	if err := registry.Register(NewK6Engine(cfg)); err != nil {
		return err
	}

	resolver := NewResourceManagerResolver(rmProvider.ResourceManager())
	c.manager = NewManager(cfg, taskStore, registry, resolver)
	return nil
}

func (c *component) Start(rt runtime.Runtime, stop <-chan struct{}) error {
	if c.manager == nil {
		return nil
	}
	recovered, err := c.manager.RecoverInterrupted(rt.AppContext())
	if err != nil {
		logger.Warnf("loadtest: recover interrupted tasks failed: %v", err)
	} else if recovered > 0 {
		logger.Infof("loadtest: marked %d incomplete task(s) from previous run as interrupted", recovered)
	}

	c.manager.RunLoop(stop)
	return nil
}

func (c *component) WaitForDone() {
	if c.manager != nil {
		c.manager.WaitForDone()
	}
}

func (c *component) Manager() *Manager {
	return c.manager
}
