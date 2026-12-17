package dockerexec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
)

const minimumDockerAPIVersion = "1.41"

type HTTPDockerEngine struct {
	baseURL string
	client *http.Client
	apiVersion string
	versionMu sync.Mutex
}

func NewHTTPDockerEngine(socketPath string) (*HTTPDockerEngine, error) {
	if strings.TrimSpace(socketPath) == "" { return nil, ErrInvalidConfig }
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableKeepAlives: false,
	}
	return &HTTPDockerEngine{
		baseURL: "http://docker",
		client: &http.Client{Transport: transport},
	}, nil
}

func newHTTPDockerEngineForTest(baseURL string, client *http.Client) *HTTPDockerEngine {
	return &HTTPDockerEngine{baseURL: baseURL, client: client}
}

func (e *HTTPDockerEngine) ensureAPIVersion(ctx context.Context) error {
	e.versionMu.Lock()
	defer e.versionMu.Unlock()
	if e.apiVersion != "" { return nil }
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, e.baseURL+"/version", nil)
	if err != nil { return err }
	response, err := e.client.Do(request)
	if err != nil { return fmt.Errorf("connect to Docker Engine version endpoint: %w", err) }
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return decodeAPIError(response)
	}
	var version struct { APIVersion string `json:"ApiVersion"` }
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&version); err != nil {
		return fmt.Errorf("decode Docker Engine version: %w", err)
	}
	if !apiVersionAtLeast(version.APIVersion, minimumDockerAPIVersion) {
		return fmt.Errorf("Docker Engine API %q is older than the supported minimum %s", version.APIVersion, minimumDockerAPIVersion)
	}
	e.apiVersion = "v" + version.APIVersion
	return nil
}

func apiVersionAtLeast(actual, minimum string) bool {
	parse := func(value string) (int,int,bool) {
		parts := strings.Split(value, ".")
		if len(parts)!=2 { return 0,0,false }
		major, err1 := strconv.Atoi(parts[0])
		minor, err2 := strconv.Atoi(parts[1])
		return major,minor,err1==nil&&err2==nil
	}
	am, an, aok := parse(actual)
	mm, mn, mok := parse(minimum)
	if !aok||!mok { return false }
	return am>mm || (am==mm && an>=mn)
}

func (e *HTTPDockerEngine) request(ctx context.Context, method, endpoint string, body io.Reader, contentType string) (*http.Response,error) {
	if endpoint!="/version" && endpoint!="/_ping" {
		if err:=e.ensureAPIVersion(ctx);err!=nil{return nil,err}
		endpoint="/"+e.apiVersion+endpoint
	}
	request,err:=http.NewRequestWithContext(ctx,method,e.baseURL+endpoint,body)
	if err!=nil{return nil,err}
	if contentType!=""{request.Header.Set("Content-Type",contentType)}
	response,err:=e.client.Do(request)
	if err!=nil{return nil,err}
	return response,nil
}

func (e *HTTPDockerEngine) doJSON(ctx context.Context, method, endpoint string, payload any, output any) error {
	var body io.Reader
	if payload!=nil {
		encoded,err:=json.Marshal(payload)
		if err!=nil{return err}
		body=bytes.NewReader(encoded)
	}
	response,err:=e.request(ctx,method,endpoint,body,"application/json")
	if err!=nil{return err}
	defer response.Body.Close()
	if response.StatusCode<200||response.StatusCode>=300{return decodeAPIError(response)}
	if output==nil{return nil}
	if err:=json.NewDecoder(io.LimitReader(response.Body,4<<20)).Decode(output);err!=nil {
		return fmt.Errorf("decode Docker Engine response for %s: %w",endpoint,err)
	}
	return nil
}

func decodeAPIError(response *http.Response) error {
	raw,_:=io.ReadAll(io.LimitReader(response.Body,1<<20))
	message:=strings.TrimSpace(string(raw))
	var payload struct{Message string `json:"message"`}
	if json.Unmarshal(raw,&payload)==nil&&payload.Message!=""{message=payload.Message}
	if message==""{message=http.StatusText(response.StatusCode)}
	return &APIError{StatusCode:response.StatusCode,Message:message}
}

func isNotFound(err error) bool {
	var apiError *APIError
	return errors.As(err,&apiError)&&apiError.StatusCode==http.StatusNotFound
}

func (e *HTTPDockerEngine) EnsureNetwork(ctx context.Context,name string) error {
	var network struct{Driver string `json:"Driver"`; Internal bool `json:"Internal"`}
	escaped:=url.PathEscape(name)
	err:=e.doJSON(ctx,http.MethodGet,"/networks/"+escaped,nil,&network)
	if isNotFound(err) {
		err=e.doJSON(ctx,http.MethodPost,"/networks/create",map[string]any{
			"Name":name,"Driver":"bridge","CheckDuplicate":true,"Internal":false,"Attachable":true,
		},nil)
		if err!=nil{return fmt.Errorf("create Docker bridge network: %w",err)}
		err=e.doJSON(ctx,http.MethodGet,"/networks/"+escaped,nil,&network)
	}
	if err!=nil{return fmt.Errorf("inspect Docker bridge network: %w",err)}
	if network.Driver!="bridge"||network.Internal {
		return fmt.Errorf("Docker network %q must be a non-internal bridge network",name)
	}
	return nil
}

// InspectImage verifies that the exact digest-pinned image is already present
// on this Docker daemon. Unlike EnsureImage, it never pulls or mutates daemon state.
func (e *HTTPDockerEngine) InspectImage(ctx context.Context, reference string) error {
	if strings.TrimSpace(reference) != reference || !digestPattern.MatchString(reference) {
		return ErrInvalidConfig
	}
	endpoint := "/images/" + url.PathEscape(reference) + "/json"
	var image struct {
		ID string `json:"Id"`
		RepoDigests []string `json:"RepoDigests"`
	}
	if err := e.doJSON(ctx, http.MethodGet, endpoint, nil, &image); err != nil {
		return fmt.Errorf("inspect locally installed digest-pinned Tool image: %w", err)
	}
	if image.ID == "" { return errors.New("Docker image inspection returned an empty image ID") }
	for _, digest := range image.RepoDigests { if digest == reference { return nil } }
	return errors.New("Docker image RepoDigests do not contain the requested immutable digest")
}
func (e *HTTPDockerEngine) EnsureImage(ctx context.Context,reference string) error {
	endpoint:="/images/"+url.PathEscape(reference)+"/json"
	var image struct{ID string `json:"Id"`; RepoDigests []string `json:"RepoDigests"`}
	err:=e.doJSON(ctx,http.MethodGet,endpoint,nil,&image)
	if isNotFound(err) {
		if !strings.Contains(reference,"@sha256:") {
			return fmt.Errorf("digest-pinned Kali image %q is not present locally and cannot be pulled by mutable tag",reference)
		}
		query:=url.Values{"fromImage":[]string{reference}}
		response,requestErr:=e.request(ctx,http.MethodPost,"/images/create?"+query.Encode(),nil,"")
		if requestErr!=nil{return fmt.Errorf("pull pinned Kali image: %w",requestErr)}
		if response.StatusCode<200||response.StatusCode>=300{
			apiErr:=decodeAPIError(response);response.Body.Close();return fmt.Errorf("pull pinned Kali image: %w",apiErr)
		}
		scanner:=bufio.NewScanner(io.LimitReader(response.Body,8<<20))
		for scanner.Scan(){
			var progress struct{Error string `json:"error"`;ErrorDetail struct{Message string `json:"message"`} `json:"errorDetail"`}
			if json.Unmarshal(scanner.Bytes(),&progress)==nil {
				if progress.Error!=""{response.Body.Close();return fmt.Errorf("Docker image pull failed: %s",progress.Error)}
				if progress.ErrorDetail.Message!=""{response.Body.Close();return fmt.Errorf("Docker image pull failed: %s",progress.ErrorDetail.Message)}
			}
		}
		scanErr:=scanner.Err()
		closeErr:=response.Body.Close()
		if scanErr!=nil{return fmt.Errorf("read Docker image pull progress: %w",scanErr)}
		if closeErr!=nil{return fmt.Errorf("close Docker image pull stream: %w",closeErr)}
		err=e.doJSON(ctx,http.MethodGet,endpoint,nil,&image)
	}
	if err!=nil{return fmt.Errorf("inspect pinned Kali image: %w",err)}
	if image.ID==""{return errors.New("Docker image inspection returned an empty image ID")}
	if strings.Contains(reference,"@sha256:") {
		found:=false
		for _,digest:=range image.RepoDigests { if digest==reference{found=true;break} }
		if !found{return errors.New("Docker image RepoDigests do not contain the requested immutable digest")}
	}
	if strings.HasPrefix(reference,"sha256:")&&image.ID!=reference{return errors.New("Docker image ID does not match the configured immutable image ID")}
	return nil
}

func (e *HTTPDockerEngine) CreateContainer(ctx context.Context,input ContainerCreate)(string,error) {
	body:=map[string]any{
		"Image":input.Image,"Cmd":input.Command,"WorkingDir":input.WorkingDirectory,
		"User":input.User,"Env":input.Environment,"Labels":input.Labels,
		"AttachStdout":true,"AttachStderr":true,"Tty":false,"OpenStdin":false,
		"HostConfig":map[string]any{
			"AutoRemove":false,"ReadonlyRootfs":true,"NetworkMode":input.Network,
			"CapDrop":[]string{"ALL"},"CapAdd":input.Capabilities,"SecurityOpt":[]string{"no-new-privileges:true"},
			"Memory":input.MemoryBytes,"NanoCpus":input.NanoCPUs,"PidsLimit":input.PidsLimit,
			"Tmpfs":map[string]string{"/tmp":"rw,nosuid,nodev,noexec"},
			"Binds":[]string{input.InputPath+":/input:ro",input.OutputPath+":/output:rw"},
			"Init":true,"PublishAllPorts":false,
		},
	}
	var response struct{ID string `json:"Id"`}
	endpoint:="/containers/create?name="+url.QueryEscape(input.Name)
	if err:=e.doJSON(ctx,http.MethodPost,endpoint,body,&response);err!=nil{return "",err}
	if response.ID==""{return "",errors.New("Docker Engine returned an empty container ID")}
	return response.ID,nil
}

func (e *HTTPDockerEngine) StartContainer(ctx context.Context,id string)error{
	return e.doJSON(ctx,http.MethodPost,"/containers/"+url.PathEscape(id)+"/start",nil,nil)
}

func (e *HTTPDockerEngine) WaitContainer(ctx context.Context,id string)(int,error){
	var response struct{StatusCode int `json:"StatusCode"`;Error *struct{Message string `json:"Message"`} `json:"Error"`}
	if err:=e.doJSON(ctx,http.MethodPost,"/containers/"+url.PathEscape(id)+"/wait?condition=not-running",nil,&response);err!=nil{return -1,err}
	if response.Error!=nil&&response.Error.Message!=""{return response.StatusCode,errors.New(response.Error.Message)}
	return response.StatusCode,nil
}

func (e *HTTPDockerEngine) ContainerLogs(ctx context.Context,id string,maxBytes int64)([]byte,[]byte,error){
	response,err:=e.request(ctx,http.MethodGet,"/containers/"+url.PathEscape(id)+"/logs?stdout=1&stderr=1&timestamps=0",nil,"")
	if err!=nil{return nil,nil,err}
	defer response.Body.Close()
	if response.StatusCode<200||response.StatusCode>=300{return nil,nil,decodeAPIError(response)}
	var raw []byte
	if maxBytes <= 0 {
		raw, err = io.ReadAll(response.Body)
	} else {
		raw, err = io.ReadAll(io.LimitReader(response.Body,maxBytes+16*1024+1))
	}
	if err != nil { return nil,nil,fmt.Errorf("read Docker container logs: %w",err) }
	if maxBytes > 0 && int64(len(raw)) > maxBytes+16*1024 { return nil,nil,ErrOutputLimit }
	stdout,stderr,err:=decodeDockerMultiplex(raw,maxBytes)
	return stdout,stderr,err
}

func decodeDockerMultiplex(raw []byte,maxBytes int64)([]byte,[]byte,error){
	stdout,stderr:=make([]byte,0),make([]byte,0)
	var total int64
	for len(raw)>0 {
		if len(raw)<8{return nil,nil,errors.New("Docker log stream contains an incomplete frame header")}
		stream:=raw[0]
		if stream!=1&&stream!=2{return nil,nil,errors.New("Docker log stream contains an unknown stream type")}
		length:=int64(binary.BigEndian.Uint32(raw[4:8]))
		if length<0||length>int64(len(raw)-8){return nil,nil,errors.New("Docker log stream contains an invalid frame length")}
		total+=length
		if maxBytes > 0 && total > maxBytes{return nil,nil,ErrOutputLimit}
		chunk:=raw[8:8+int(length)]
		if stream==1{stdout=append(stdout,chunk...)}else{stderr=append(stderr,chunk...)}
		raw=raw[8+int(length):]
	}
	return stdout,stderr,nil
}

func (e *HTTPDockerEngine) StopContainer(ctx context.Context,id string,timeout int)error{
	endpoint:="/containers/"+url.PathEscape(id)+"/stop?t="+strconv.Itoa(timeout)
	err:=e.doJSON(ctx,http.MethodPost,endpoint,nil,nil)
	if isNotFound(err){return nil}
	return err
}

func (e *HTTPDockerEngine) RemoveContainer(ctx context.Context,id string)error{
	err:=e.doJSON(ctx,http.MethodDelete,"/containers/"+url.PathEscape(id)+"?force=true&v=true",nil,nil)
	if isNotFound(err){return nil}
	return err
}

func (e *HTTPDockerEngine) apiEndpoint(parts ...string)string{
	return path.Join(append([]string{"/"+e.apiVersion},parts...)...)
}


// RemoveImage removes only the exact digest-pinned image supplied by a
// reviewed Tool Manifest. It deliberately never forces removal: containers
// or other workloads still referencing the image must prevent uninstall.
func (e *HTTPDockerEngine) RemoveImage(ctx context.Context, reference string) error {
	if strings.TrimSpace(reference) != reference || !digestPattern.MatchString(reference) {
		return ErrInvalidConfig
	}
	endpoint := "/images/" + url.PathEscape(reference) + "?force=false&noprune=false"
	response, err := e.request(ctx, http.MethodDelete, endpoint, nil, "")
	if err != nil {
		return fmt.Errorf("remove digest-pinned tool image: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("remove digest-pinned tool image: %w", decodeAPIError(response))
	}
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read Docker image removal response: %w", err)
	}
	return nil
}
