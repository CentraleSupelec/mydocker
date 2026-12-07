package fr.centralesupelec.thuv.autoscaling.service;

import fr.centralesupelec.gRPC.InitAutoscalingRequest;
import fr.centralesupelec.gRPC.InitAutoscalingResponse;
import fr.centralesupelec.gRPC.containerServiceGrpc;
import fr.centralesupelec.thuv.mappers.ClusterMapper;
import fr.centralesupelec.thuv.mappers.ComputeTypeMapper;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.ResourceRegion;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.ComputeTypeRepository;
import fr.centralesupelec.thuv.scale_up.model.OVHRegion;
import fr.centralesupelec.thuv.scale_up.model.OVHResource;
import fr.centralesupelec.thuv.scale_up.repository.OVHRegionRepository;
import fr.centralesupelec.thuv.scale_up.repository.OVHResourceRepository;
import fr.centralesupelec.thuv.scale_up.repository.ResourceRegionRepository;
import io.grpc.ManagedChannel;
import io.grpc.Server;
import io.grpc.inprocess.InProcessChannelBuilder;
import io.grpc.inprocess.InProcessServerBuilder;
import io.grpc.stub.StreamObserver;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * The push of the autoscaled types to the Go API names the type an administrator just created or
 * saved (InitAutoscalingRequest.changedOwner, field 2), so that the Go API can start creating VMs
 * again for a type it had stopped. Every other push names no type.
 */
class InitAutoscalingChangedOwnerTest {
    private final List<InitAutoscalingRequest> received = new ArrayList<>();
    private final ComputeTypeRepository computeTypeRepository = mock(ComputeTypeRepository.class);
    private final ClusterRepository clusterRepository = mock(ClusterRepository.class);
    private final Cluster cluster =
            new Cluster().setId(1L).setName("a").setGoAddress("go").setGoPort(50000).setDeploymentEnabled(true);

    private ManagedChannel channel;
    private Server server;
    private InitAutoscalingService service;

    @BeforeEach
    void aGoApiThatRecordsWhatItIsSent() throws Exception {
        String name = "autoscaling-changed-owner-" + UUID.randomUUID();
        server = InProcessServerBuilder.forName(name).directExecutor()
                .addService(new containerServiceGrpc.containerServiceImplBase() {
                    @Override
                    public void initAutoscaling(InitAutoscalingRequest request, StreamObserver<InitAutoscalingResponse> out) {
                        received.add(request);
                        out.onNext(InitAutoscalingResponse.getDefaultInstance());
                        out.onCompleted();
                    }
                }).build().start();
        channel = InProcessChannelBuilder.forName(name).directExecutor().build();
        ComputeTypeMapper mapper = new ComputeTypeMapper(
                mock(OVHRegionRepository.class),
                mock(OVHResourceRepository.class),
                mock(ResourceRegionRepository.class),
                mock(ClusterRepository.class),
                new ClusterMapper());
        service = new InitAutoscalingService(Map.of("a", channel), computeTypeRepository, mapper, clusterRepository);
        ComputeType gpu = new ComputeType().setTechnicalName("gpu-a").setMinIdleNodesCount(1L).setMaxNodesCount(3L).setManualNodesCount(0L);
        gpu.getAutoscalingResourcesRegions().add(new ResourceRegion()
                .setComputeType(gpu)
                .setResource(new OVHResource().setType("b3-8"))
                .setRegion(new OVHRegion().setRegion("GRA11").setImageId("img-1")));
        ComputeType off = new ComputeType().setTechnicalName("off").setMaxNodesCount(0L);
        when(computeTypeRepository.findByCluster(cluster)).thenReturn(List.of(gpu, off));
    }

    @AfterEach
    void tearDown() {
        channel.shutdownNow();
        server.shutdownNow();
    }

    @Test
    void thePushOfASavedTypeNamesThatTypeAndStillCarriesTheCompleteList() throws Exception {
        service.sendInitRequest(cluster, "gpu-a");

        assertThat(received).hasSize(1);
        InitAutoscalingRequest push = received.get(0);
        assertThat(push.getChangedOwner()).isEqualTo("gpu-a");
        assertThat(push.getOwnersMap().keySet()).containsExactly("gpu-a");
        assertThat(push.getOwnersMap().get("gpu-a").getMaxNodesCount()).isEqualTo(3L);
    }

    // Guard, green today: the push of a delete, and the one after a deployment, name no type.
    @Test
    void aPushWithNoSavedTypeNamesNoTypeAndTheDeploymentPushIsOne() throws Exception {
        service.sendInitRequest(cluster);

        assertThat(received).hasSize(1);
        assertThat(received.get(0).getChangedOwner()).isEmpty();
        assertThat(received.get(0).getOwnersMap().keySet()).containsExactly("gpu-a");

        when(clusterRepository.findAll()).thenReturn(List.of(cluster));
        service.init();
        service.initAutoscalingByCluster(cluster);

        assertThat(received).hasSize(2);
        assertThat(received.get(1).getChangedOwner()).isEmpty();
    }

    // Guard, green today: the shared value, field 2 of InitAutoscalingRequest, a string. The Go
    // API reads the same field number.
    @Test
    void theChangedOwnerIsFieldTwoOfInitAutoscalingRequestOnTheWire() {
        byte[] onTheWire = InitAutoscalingRequest.newBuilder().setChangedOwner("gpu-a").build().toByteArray();

        assertThat(onTheWire).containsExactly(0x12, 0x05, 'g', 'p', 'u', '-', 'a');
        assertThat(InitAutoscalingRequest.getDefaultInstance().toByteArray()).isEmpty();
    }
}
