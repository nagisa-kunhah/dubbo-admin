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
	"context"
	"encoding/json"
	"fmt"
	"strings"

	dubboconstant "dubbo.apache.org/dubbo-go/v3/common/constant"

	meshproto "github.com/apache/dubbo-admin/api/mesh/v1alpha1"
	"github.com/apache/dubbo-admin/pkg/common/bizerror"
	"github.com/apache/dubbo-admin/pkg/common/constants"
	"github.com/apache/dubbo-admin/pkg/core/manager"
	meshresource "github.com/apache/dubbo-admin/pkg/core/resource/apis/mesh/v1alpha1"
	coremodel "github.com/apache/dubbo-admin/pkg/core/resource/model"
	"github.com/apache/dubbo-admin/pkg/core/store/index"
)

// TargetResolver resolves a service/method/instance target against Admin's discovered metadata.
type TargetResolver interface {
	Resolve(ctx context.Context, target TargetSpec) (*TargetSnapshot, error)
}

// ResourceManagerResolver resolves load test targets using Admin's ResourceManager,
// reusing the exact same metadata and endpoint resolution rules as Service Debug generic invoke.
type ResourceManagerResolver struct {
	rm manager.ResourceManager
}

var _ TargetResolver = (*ResourceManagerResolver)(nil)

func NewResourceManagerResolver(rm manager.ResourceManager) *ResourceManagerResolver {
	return &ResourceManagerResolver{rm: rm}
}

func (r *ResourceManagerResolver) Resolve(_ context.Context, target TargetSpec) (*TargetSnapshot, error) {
	if r == nil || r.rm == nil {
		return nil, bizerror.New(bizerror.InternalError, "resource manager is not initialized")
	}

	target.Mesh = strings.TrimSpace(target.Mesh)
	target.ServiceName = strings.TrimSpace(target.ServiceName)
	target.Group = strings.TrimSpace(target.Group)
	target.Version = strings.TrimSpace(target.Version)
	target.MethodName = strings.TrimSpace(target.MethodName)
	target.Signature = strings.TrimSpace(target.Signature)
	target.InstanceName = strings.TrimSpace(target.InstanceName)

	if target.Mesh == "" {
		return nil, bizerror.New(bizerror.InvalidArgument, "mesh is required")
	}
	if target.ServiceName == "" {
		return nil, bizerror.New(bizerror.InvalidArgument, "serviceName is required")
	}
	if target.MethodName == "" {
		return nil, bizerror.New(bizerror.InvalidArgument, "methodName is required")
	}
	if target.Signature == "" {
		return nil, bizerror.New(bizerror.InvalidArgument, "signature is required")
	}
	if target.InstanceName == "" {
		return nil, bizerror.New(bizerror.InvalidArgument, "instanceName is required")
	}

	instanceRes, exists, err := manager.GetByKey[*meshresource.InstanceResource](
		r.rm,
		meshresource.InstanceKind,
		coremodel.BuildResourceKey(target.Mesh, target.InstanceName),
	)
	if err != nil {
		return nil, err
	}
	if !exists || instanceRes == nil || instanceRes.Spec == nil {
		return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("instance %s not found", target.InstanceName))
	}
	if instanceRes.Spec.AppName == "" || instanceRes.Spec.Ip == "" || instanceRes.Spec.RpcPort <= 0 {
		return nil, bizerror.New(
			bizerror.InvalidArgument,
			fmt.Sprintf("instance %s is not a valid rpc invoke target", target.InstanceName),
		)
	}

	serviceKey := target.ServiceName + constants.ColonSeparator + target.Version + constants.ColonSeparator + target.Group
	metadataList, err := manager.ListByIndexes[*meshresource.ServiceProviderMetadataResource](
		r.rm,
		meshresource.ServiceProviderMetadataKind,
		[]index.IndexCondition{
			{IndexName: index.ByMeshIndex, Value: target.Mesh, Operator: index.Equals},
			{IndexName: index.ByServiceProviderServiceKey, Value: serviceKey, Operator: index.Equals},
		},
	)
	if err != nil {
		return nil, err
	}

	resolvedMethod := findServiceMethod(metadataList, target.MethodName, target.Signature)
	if resolvedMethod == nil {
		return nil, bizerror.New(
			bizerror.NotFoundError,
			fmt.Sprintf("method %s (%s) not found for service %s", target.MethodName, target.Signature, target.ServiceName),
		)
	}

	rpcInstanceName := meshresource.BuildInstanceResName(
		instanceRes.Spec.AppName,
		instanceRes.Spec.Ip,
		instanceRes.Spec.RpcPort,
	)
	rpcInstanceRes, exists, err := manager.GetByKey[*meshresource.RPCInstanceResource](
		r.rm,
		meshresource.RPCInstanceKind,
		coremodel.BuildResourceKey(instanceRes.Mesh, rpcInstanceName),
	)
	if err != nil {
		return nil, err
	}
	if !exists || rpcInstanceRes == nil || rpcInstanceRes.Spec == nil {
		return nil, bizerror.New(
			bizerror.NotFoundError,
			fmt.Sprintf("rpc instance not found for instance %s", instanceRes.Spec.Name),
		)
	}

	protocol, port, err := pickSupportedEndpoint(rpcInstanceRes)
	if err != nil {
		return nil, err
	}
	serialization := pickSerialization(rpcInstanceRes)
	targetURL := fmt.Sprintf("%s://%s:%d", protocol, rpcInstanceRes.Spec.GetIp(), port)

	paramTypes := make([]string, len(resolvedMethod.GetParameterTypes()))
	copy(paramTypes, resolvedMethod.GetParameterTypes())

	return &TargetSnapshot{
		TargetSpec:     target,
		AppName:        instanceRes.Spec.AppName,
		IP:             rpcInstanceRes.Spec.GetIp(),
		Port:           port,
		Protocol:       protocol,
		Serialization:  serialization,
		URL:            targetURL,
		ParameterTypes: paramTypes,
	}, nil
}

func findServiceMethod(metadataList []*meshresource.ServiceProviderMetadataResource, methodName, signature string) *meshproto.Method {
	for _, metadata := range metadataList {
		if metadata == nil || metadata.Spec == nil {
			continue
		}
		for _, method := range metadata.Spec.Methods {
			if method == nil {
				continue
			}
			sig := strings.Join(method.GetParameterTypes(), ",") + "->" + method.GetReturnType()
			if method.GetName() == methodName && sig == signature {
				return method
			}
		}
	}
	return nil
}

func pickSupportedEndpoint(rpcInstanceRes *meshresource.RPCInstanceResource) (string, int64, error) {
	endpoints := rpcInstanceRes.Spec.GetEndpoints()
	if len(endpoints) == 0 {
		return "", 0, bizerror.New(
			bizerror.NotFoundError,
			fmt.Sprintf("rpc instance %s has no available rpc endpoints", rpcInstanceRes.Spec.GetName()),
		)
	}
	for _, ep := range endpoints {
		proto := strings.TrimSpace(ep.GetProtocol())
		if proto == dubboconstant.DubboProtocol || proto == dubboconstant.TriProtocol {
			return proto, ep.GetPort(), nil
		}
	}
	return "", 0, bizerror.New(
		bizerror.InvalidArgument,
		fmt.Sprintf("rpc instance %s has no supported dubbo/tri endpoint", rpcInstanceRes.Spec.GetName()),
	)
}

func pickSerialization(rpcInstanceRes *meshresource.RPCInstanceResource) string {
	if s := strings.TrimSpace(rpcInstanceRes.Spec.GetSerialization()); s != "" {
		return s
	}
	for _, item := range strings.Split(rpcInstanceRes.Spec.GetPreferSerialization(), ",") {
		if s := strings.TrimSpace(item); s != "" {
			return s
		}
	}
	return dubboconstant.Hessian2Serialization
}

// PrepareDatasetLines validates payload arguments against method parameter types and
// normalizes them into compact JSON array lines (one JSON array per invocation row).
func PrepareDatasetLines(parameterTypes []string, payload PayloadConfig) ([]string, PayloadSummary, error) {
	const maxDatasetBytes, maxDatasetLines = 1 << 20, 10000
	if len(payload.DatasetText) > maxDatasetBytes {
		return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, "datasetText exceeds 1 MiB")
	}
	if strings.Count(strings.TrimSuffix(payload.DatasetText, "\n"), "\n") >= maxDatasetLines {
		return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, "datasetText exceeds 10000 lines")
	}
	mode := payload.Mode
	if mode == "" {
		mode = PayloadModeFixed
	}

	var lines []string
	switch mode {
	case PayloadModeFixed:
		args := payload.Args
		if args == nil {
			args = []json.RawMessage{}
		}
		if len(args) != len(parameterTypes) {
			return nil, PayloadSummary{}, bizerror.New(
				bizerror.InvalidArgument,
				fmt.Sprintf("method expects %d parameter(s), got %d", len(parameterTypes), len(args)),
			)
		}
		for i, raw := range args {
			if !json.Valid(raw) {
				return nil, PayloadSummary{}, bizerror.New(
					bizerror.InvalidArgument,
					fmt.Sprintf("argument at index %d is not valid JSON", i),
				)
			}
		}
		encoded, err := json.Marshal(args)
		if err != nil {
			return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("encode args failed: %v", err))
		}
		lines = []string{string(encoded)}

	case PayloadModeJSONL:
		rawLines := strings.Split(payload.DatasetText, "\n")
		for idx, rawLine := range rawLines {
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" {
				continue
			}
			var row []json.RawMessage
			if err := json.Unmarshal([]byte(trimmed), &row); err != nil {
				return nil, PayloadSummary{}, bizerror.New(
					bizerror.InvalidArgument,
					fmt.Sprintf("dataset line %d must be a JSON array: %v", idx+1, err),
				)
			}
			if len(row) != len(parameterTypes) {
				return nil, PayloadSummary{}, bizerror.New(
					bizerror.InvalidArgument,
					fmt.Sprintf("dataset line %d expects %d parameter(s), got %d", idx+1, len(parameterTypes), len(row)),
				)
			}
			compact, err := json.Marshal(row)
			if err != nil {
				return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("dataset line %d invalid: %v", idx+1, err))
			}
			lines = append(lines, string(compact))
		}
		if len(lines) == 0 {
			return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, "jsonl dataset must contain at least one non-empty row")
		}

	default:
		return nil, PayloadSummary{}, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("unsupported payload mode %q", mode))
	}

	summary := PayloadSummary{
		Mode:            mode,
		DatasetRows:     len(lines),
		AttachmentCount: len(payload.Attachments),
	}
	return lines, summary, nil
}
