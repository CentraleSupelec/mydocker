package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"io"
	"math/rand"
	"net"
	_ "net/http/pprof"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/go-co-op/gocron"
	"github.com/spf13/viper"

	pb "github.com/centralesupelec/mydocker/docker-api/protobuf"

	"net/http"

	"github.com/docker/cli/cli/connhelper"

	"github.com/docker/docker/client"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"fmt"
	"strings"

	"github.com/Workiva/go-datastructures/queue"
	log "github.com/sirupsen/logrus"
)

type config struct {
	DockerConfig            dockerConfig
	AdminImage              string
	Port                    int
	Worker                  int
	PortThreshold           int64
	PortSize                int64
	PortMin                 uint32
	PortMax                 uint32
	PortWorkerInterval      string
	DefaultNanoCPUsLimit    int64
	DefaultMemoryBytesLimit int64
	BuildRegistryAddress    string
	BuildImageRepository    string
	BuildImage              string
	LogLevel                string
	CephFSPrefix            string
	CephServiceName         string
	MaxRecvMsgSize          int
	CephCluster             string
	KeyringUser             string
	CephPool                string
	DeployImage             string
	Environment             string
	RegistryCredentials     []registryCredential
	AutoscalingStateBaseUrl string
	// BackUrl, BackClusterName, BackToken: where the autoscaling config is pulled at startup.
	BackUrl                 string
	BackClusterName         string
	BackToken               string
	ContainerStatusInterval string
	ScaleUpInterval         string
	ScaleUpCooldown         string
	ScaleDownInterval       string
	EmailUsername           string
	EmailPassword           string
	EmailServer             string
	EmailPort               int
	EmailFrom               string
	EmailTo                 []string
	LogsTimeout             string
	ScaleDownRemoveNonEmpty bool
	// ScaleDownAbsentGracePeriod: Go duration, default 15m.
	ScaleDownAbsentGracePeriod string
	DeployEnvSecrets        []string
	PrecreateVolume         bool
	StopScaleUpFilePath     string
	StopScaleDownFilePath   string
	ReverseProxyUrl         string
	CaddyOverlayNetwork     string
	CaddyInternalNetwork    string
	CaddyTlsInternal        bool
	CaddyTlsCertificatePath string
	CaddyTlsKeyPath         string
	CaddyStreamCloseDelay   string
	StudentVolumeSize       int
	LogsTimestamps          bool
	LogsDetails             bool
	LogsTailLines           int
	LogsMaxTasks            int
	VolumeInitWalkSeconds   int
	StudentVolumeSeed       bool
	Monolithic              bool
	GRPCServerCertPath      string
	GRPCServerKeyPath       string
	GRPCClientCAPath        string
	RcloneS3Type            string
	RcloneS3Provider        string
	RcloneS3AccessKeyID     string
	RcloneS3SecretAccessKey string
	RcloneS3Region          string
	RcloneS3Endpoint        string
	TerraformAwsS3Endpoint  string
	TerraformRegion         string
	HostsFilePath           string
	VolumeMounts            []volumeMount
	// DeployTimeout: Go duration, longest a deploy container may run. Default 60m.
	DeployTimeout string
}

type dockerConfig struct {
	Host string
}

type registryCredential struct {
	Username string
	Password string
	Address  string
}

type volumeMount struct {
	Source string
	Target string
}

const defaultMaxRecvMsgSize = 5 * 1024 * 1024 * 1024

// Keeps a chatty environment from filling a gRPC message and a browser modal.
// Applied per task, so the whole response can still hold several of these.
const defaultLogsTailLines = 2000

// Bounds how many task log streams one logs request reads. Swarm's own task
// history limit is usually five per slot, so this only bites an environment that
// has churned unusually.
const defaultLogsMaxTasks = 20

// Caps the ownership walk of a volume-init, so a lab start with a forced run uid
// waits at most this long for it. At about 160 us per entry over NFS, 120 s
// covers a walk with nothing to fix of about 750 000 entries.
const defaultVolumeInitWalkSeconds = 120

var c config

type server struct {
	dockerClient *client.Client
	ports        *queue.Queue
	pb.UnimplementedContainerServiceServer
	cronScheduler              *gocron.Scheduler
	containersToWatch          map[string]bool
	containersToWatchMutex     sync.RWMutex
	containerStatusResponseOut chan *pb.ContainerStatusResponse
}

func init() {
	rand.Seed(time.Now().UTC().UnixNano())
}

func (s *server) GetContainer(stream pb.ContainerService_GetContainerServer) error {
	// chan for input request and response
	in, out := make(chan *pb.ContainerRequest, c.Worker), make(chan *pb.ContainerResponse, c.Worker)
	done := make(chan struct{})
	createRbdImageIn, createRbdImageOut := make(chan CreateRbdImageWorkerRequest, c.Worker), make(chan CreateRbdImageWorkerResponse, c.Worker)
	var workersRbdImageOut []chan CreateRbdImageWorkerResponse

	// Create Go worker
	for w := 0; w < c.Worker; w++ {
		workerRbdImageOut := make(chan CreateRbdImageWorkerResponse, c.Worker)
		workersRbdImageOut = append(workersRbdImageOut, workerRbdImageOut)
		go getOrCreateContainer(in, out, s.dockerClient, s.ports, createRbdImageIn, workerRbdImageOut, w)
		go CreateRbdImageWorker(createRbdImageIn, createRbdImageOut)
	}

	go func() {
		for {
			select {
			case data := <-out:
				_ = stream.Send(data)
			case <-done:
				return
			}
		}
	}()

	// Send createRbdImageOut to worker
	go func() {
		for r := range createRbdImageOut {
			if len(workersRbdImageOut) > r.workerIndex {
				workersRbdImageOut[r.workerIndex] <- r
			} else {
				log.Errorf("failed to send create rdb image response to worker for service name %s, with workerId %d", r.imageName, r.workerIndex)
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}
func (s *server) SaveData(stream pb.ContainerService_SaveDataServer) error {
	// chan for input request and response
	in, out := make(chan *pb.SaveDataRequest, c.Worker), make(chan *pb.SaveDataResponse, c.Worker)
	done := make(chan struct{})

	// Create Go worker
	for w := 1; w <= c.Worker; w++ {
		go saveData(in, out, s.dockerClient)
	}

	go func() {
		for {
			select {
			case data := <-out:
				_ = stream.Send(data)
			case <-done:
				return
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}

func (s *server) GetAdminContainer(stream pb.ContainerService_GetAdminContainerServer) error {
	// chan for input request and response
	in, out := make(chan *pb.AdminContainerRequest, c.Worker), make(chan *pb.AdminContainerResponse, c.Worker)
	done := make(chan struct{})

	// Create Go worker
	go getOrCreateAdminContainer(in, out, s.dockerClient, s.ports)

	go func() {
		for {
			select {
			case data := <-out:
				_ = stream.Send(data)
			case <-done:
				return
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}

func (s *server) GetContainerStatus(stream pb.ContainerService_GetContainerStatusServer) error {
	// chan for input request and response
	in := make(chan *pb.ContainerStatusRequest)
	s.containerStatusResponseOut = make(chan *pb.ContainerStatusResponse)
	done := make(chan struct{})

	if s.containersToWatch == nil {
		s.containersToWatch = make(map[string]bool)
	}

	service := newContainerStatusService(
		s.dockerClient,
		log.WithFields(log.Fields{"service": "containerStatus"}),
		s.containersToWatch,
		&s.containersToWatchMutex,
		&s.containerStatusResponseOut,
	)

	// Create Go worker
	go configureContainerStatus(in, &service)
	go setupContainerStatusCron(&service, s.cronScheduler)

	go func() {
		for {
			select {
			case data := <-s.containerStatusResponseOut:
				_ = stream.Send(data)
			case <-done:
				return
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}

func (s *server) BuildDockerImage(stream pb.ContainerService_BuildDockerImageServer) error {
	// chan for input request and response
	in, out := make(chan *pb.DockerImageRequest, c.Worker), make(chan *pb.DockerImageResponse, c.Worker)
	done := make(chan struct{})

	for w := 1; w <= 5; w++ {
		go buildDockerImageWorker(in, out, s.dockerClient)
	}

	go func() {
		for {
			select {
			case data := <-out:
				err := stream.Send(data)
				if err != nil {
					log.Errorf("Got an while responding build docker image %s", err)
				}
			case <-done:
				return
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			log.Error(err)
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}

// StopDockerImageBuild is a unary call of its own, not a message on the build stream, because the
// stream may be the broken part of a stuck build. The outcome is in the response, never a gRPC error.
func (s *server) StopDockerImageBuild(ctx context.Context, request *pb.StopDockerImageBuildRequest) (*pb.StopDockerImageBuildResponse, error) {
	return stopDockerImageBuild(ctx, s.dockerClient, request.GetBuildId()), nil
}

func (s *server) ShutdownContainer(stream pb.ContainerService_ShutdownContainerServer) error {
	// chan for input request and response
	in, out := make(chan *pb.ShutdownContainerRequest, c.Worker), make(chan *pb.ShutdownContainerResponse, c.Worker)
	done := make(chan struct{})

	for w := 1; w <= 5; w++ {
		go shutdownContainer(in, out, s.dockerClient)
	}

	go func() {
		for {
			select {
			case data := <-out:
				err := stream.Send(data)
				if err != nil {
					log.Errorf("Got an error while responding shutdown %s", err)
				}
			case <-done:
				return
			}
		}
	}()

	for {
		req, err := stream.Recv()
		if err == io.EOF {
			log.Error(err)
			close(in)
			close(done)
			break
		} else if err != nil {
			log.Error(err)
			return err
		}
		in <- req
	}
	return nil
}

func NewDockerClient(dockerConfig dockerConfig) (*client.Client, error) {
	dockerHost := dockerConfig.Host
	if dockerHost != "" {
		if !strings.HasPrefix(dockerHost, "ssh://") {
			return nil, fmt.Errorf("only ssh hosts are allowed, got: %s", dockerHost)
		}
		helper, err := connhelper.GetConnectionHelper(dockerHost)
		if err != nil {
			return nil, err
		}

		httpClient := &http.Client{
			Transport: &http.Transport{
				DialContext: helper.Dialer,
			},
		}

		var clientOpts []client.Opt

		clientOpts = append(clientOpts,
			client.WithHTTPClient(httpClient),
			client.WithHost(helper.Host),
			client.WithDialContext(helper.Dialer),
			client.WithVersion("1.44"),
		)
		cli, err := client.NewClientWithOpts(clientOpts...)
		if err != nil {
			return nil, err
		}
		return cli, nil
	}
	cli, err := client.NewClientWithOpts(client.WithVersion("1.44"))
	if err != nil {
		return nil, err
	}
	return cli, nil
}

func main() {
	if c.Environment == "dev" {
		log.Println("Enabling pprof for profiling")
		go func() {
			log.Println(http.ListenAndServe("0.0.0.0:6060", nil))
		}()
	}

	configPath := flag.String(
		"config-path",
		"",
		"extra location of config.yml",
	)
	flag.Parse()
	viper.SetConfigName("config")           // name of config file (without extension)
	viper.SetConfigType("yaml")             // REQUIRED if the config file does not have the extension in the name
	viper.AddConfigPath("/etc/docker-api/") // path to look for the config file in
	if *configPath != "" {
		viper.AddConfigPath(*configPath)
	}
	viper.AddConfigPath(".") // optionally look for config in the working directory
	viper.SetDefault("MaxRecvMsgSize", defaultMaxRecvMsgSize)
	viper.SetDefault("BuildImageRepository", "dev")
	viper.SetDefault("StopScaleUpFilePath", "/etc/docker-api/stop-scale-up")
	viper.SetDefault("StopScaleDownFilePath", "/etc/docker-api/stop-scale-down")
	viper.SetDefault("ReverseProxyUrl", "localhost")
	viper.SetDefault("CaddyOverlayNetwork", "caddy-overlay")
	// Internal (no egress) overlay that Caddy also joins. Empty refuses noInternet labs.
	viper.SetDefault("CaddyInternalNetwork", "")
	viper.SetDefault("CaddyTlsInternal", false)
	viper.SetDefault("CaddyTlsCertificatePath", "/etc/ssl/caddy_reverse_proxy/cert.pem")
	viper.SetDefault("CaddyTlsKeyPath", "/etc/ssl/caddy_reverse_proxy/key.pem")
	viper.SetDefault("GRPCServerCertPath", "/etc/ssl/server/server.crt")
	viper.SetDefault("GRPCServerKeyPath", "/etc/ssl/server/server.key")
	viper.SetDefault("GRPCClientCAPath", "/etc/ssl/server/ca.crt")
	viper.SetDefault("CaddyStreamCloseDelay", "4h")
	viper.SetDefault("ContainerStatusInterval", "1s")
	viper.SetDefault("PortWorkerInterval", "5s")
	viper.SetDefault("LogsTimestamps", true)
	viper.SetDefault("LogsDetails", false)
	viper.SetDefault("LogsTailLines", defaultLogsTailLines)
	viper.SetDefault("LogsMaxTasks", defaultLogsMaxTasks)
	viper.SetDefault("VolumeInitWalkSeconds", defaultVolumeInitWalkSeconds)
	viper.SetDefault("StudentVolumeSeed", true)
	viper.SetDefault("Monolithic", true)
	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); ok {
			log.Panicf("Failed to find config file: %v", err)
		} else {
			log.Panic(err)
		}
	}
	err := viper.Unmarshal(&c)
	if err != nil {
		log.Panic(err)
	}

	level, err := log.ParseLevel(c.LogLevel)
	if err != nil {
		level = log.WarnLevel
	}
	log.SetLevel(level)

	//docker client
	cli, err := NewDockerClient(c.DockerConfig)
	if err != nil {
		log.Panicf("Erreur de connexion à Docker: %s", err)
	}

	// chan for port and launch port worker
	ports := queue.New(c.PortSize)
	ctx := context.Background()
	go portsWorker(ctx, ports, cli)

	// create cron job
	cronS := gocron.NewScheduler(time.UTC)
	cronS.SingletonModeAll()
	addCleaningCron(cronS, cli)
	cronS.StartAsync()

	serverCert, err := tls.LoadX509KeyPair(c.GRPCServerCertPath, c.GRPCServerKeyPath)
	if err != nil {
		log.Fatalf("failed to load server key pair: %v", err)
	}

	caCert, err := os.ReadFile(c.GRPCClientCAPath)
	if err != nil {
		log.Fatalf("failed to read CA certificate: %v", err)
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caCert) {
		log.Fatalf("failed to append CA certificate")
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientCAs:    caPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		NextProtos:   []string{"h2"},
	}

	creds := credentials.NewTLS(tlsConfig)
	log.Printf(creds.Info().ProtocolVersion)
	binding := ":" + strconv.Itoa(c.Port)
	lis, err := net.Listen("tcp", binding)
	if err != nil {
		log.Panicf("failed to listen: %v", err)
	}
	log.Printf("Listening on %s with TLS", binding)
	s := grpc.NewServer(
		grpc.Creds(creds),
		grpc.MaxRecvMsgSize(c.MaxRecvMsgSize),
	)
	srv := &server{dockerClient: cli, ports: ports, cronScheduler: cronS}
	pb.RegisterContainerServiceServer(s, srv)
	startAutoscalingPull(srv)
	if err := s.Serve(lis); err != nil {
		log.Panicf("failed to serve: %v", err)
	}
}
