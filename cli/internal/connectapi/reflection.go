package connectapi

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// serviceNames returns the names of the services that handlers mount.
func serviceNames(handlers []Handler) []string {
	names := make([]string, 0, len(handlers))
	for _, handler := range handlers {
		names = append(names, strings.Trim(handler.ServicePath, "/"))
	}
	return names
}

// reflectionHandlers returns the gRPC reflection handlers. Reflection
// publishes the services in serviceNames, which are the services that the
// public listener mounts. The reflection resolver holds only the files of
// these services and the files that they import, so internal chatto.core
// types stay hidden.
func reflectionHandlers(options []connect.HandlerOption, serviceNames []string) []Handler {
	resolver := mustPublicReflectionResolver(serviceNames)
	reflector := grpcreflect.NewReflector(
		grpcreflect.NamerFunc(func() []string {
			return append([]string(nil), serviceNames...)
		}),
		grpcreflect.WithDescriptorResolver(resolver),
		grpcreflect.WithExtensionResolver(publicExtensionResolver{files: resolver}),
	)
	v1Path, v1Handler := grpcreflect.NewHandlerV1(reflector, options...)
	v1AlphaPath, v1AlphaHandler := grpcreflect.NewHandlerV1Alpha(reflector, options...)
	return []Handler{
		newPublicReflectionHandler(v1Path, v1Handler),
		newPublicReflectionHandler(v1AlphaPath, v1AlphaHandler),
	}
}

func newPublicReflectionHandler(path string, handler http.Handler) Handler {
	return Handler{
		ServicePath: path,
		Handler:     handler,
		AuthPolicy:  AuthPolicyPublic,
	}
}

func mustPublicReflectionResolver(serviceNames []string) *protoregistry.Files {
	resolver, err := publicReflectionResolver(serviceNames)
	if err != nil {
		panic(err)
	}
	return resolver
}

func publicReflectionResolver(serviceNames []string) (*protoregistry.Files, error) {
	seen := make(map[string]*descriptorpb.FileDescriptorProto)
	var addFile func(protoreflect.FileDescriptor)
	addFile = func(file protoreflect.FileDescriptor) {
		if file == nil || file.IsPlaceholder() {
			return
		}
		path := file.Path()
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = protodesc.ToFileDescriptorProto(file)
		imports := file.Imports()
		for i := 0; i < imports.Len(); i++ {
			addFile(imports.Get(i).FileDescriptor)
		}
	}

	for _, serviceName := range serviceNames {
		desc, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(serviceName))
		if err != nil {
			return nil, fmt.Errorf("find service descriptor %q: %w", serviceName, err)
		}
		service, ok := desc.(protoreflect.ServiceDescriptor)
		if !ok {
			return nil, fmt.Errorf("descriptor %q is %T, want protoreflect.ServiceDescriptor", serviceName, desc)
		}
		addFile(service.ParentFile())
	}

	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	files := make([]*descriptorpb.FileDescriptorProto, 0, len(paths))
	for _, path := range paths {
		files = append(files, seen[path])
	}
	resolver, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{File: files})
	if err != nil {
		return nil, fmt.Errorf("build public reflection descriptor resolver: %w", err)
	}
	return resolver, nil
}

type publicExtensionResolver struct {
	files protodesc.Resolver
}

func (r publicExtensionResolver) FindExtensionByName(field protoreflect.FullName) (protoreflect.ExtensionType, error) {
	extension, err := protoregistry.GlobalTypes.FindExtensionByName(field)
	if err != nil {
		return nil, err
	}
	if !r.allows(extension.TypeDescriptor()) {
		return nil, protoregistry.NotFound
	}
	return extension, nil
}

func (r publicExtensionResolver) FindExtensionByNumber(message protoreflect.FullName, number protoreflect.FieldNumber) (protoreflect.ExtensionType, error) {
	extension, err := protoregistry.GlobalTypes.FindExtensionByNumber(message, number)
	if err != nil {
		return nil, err
	}
	if !r.allows(extension.TypeDescriptor()) {
		return nil, protoregistry.NotFound
	}
	return extension, nil
}

func (r publicExtensionResolver) RangeExtensionsByMessage(message protoreflect.FullName, f func(protoreflect.ExtensionType) bool) {
	protoregistry.GlobalTypes.RangeExtensionsByMessage(message, func(extension protoreflect.ExtensionType) bool {
		if !r.allows(extension.TypeDescriptor()) {
			return true
		}
		return f(extension)
	})
}

func (r publicExtensionResolver) allows(desc protoreflect.Descriptor) bool {
	if desc == nil || desc.ParentFile() == nil {
		return false
	}
	_, err := r.files.FindFileByPath(desc.ParentFile().Path())
	return err == nil
}
