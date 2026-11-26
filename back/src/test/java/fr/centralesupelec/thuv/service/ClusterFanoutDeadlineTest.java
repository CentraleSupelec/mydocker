package fr.centralesupelec.thuv.service;

import com.google.protobuf.Empty;
import fr.centralesupelec.gRPC.ConnectedUsersByCourseIdMapResponse;
import fr.centralesupelec.gRPC.CourseIds;
import fr.centralesupelec.gRPC.CourseIdsByUserIdMapResponse;
import fr.centralesupelec.gRPC.containerServiceGrpc;
import fr.centralesupelec.thuv.ClusterChannels;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import io.grpc.ManagedChannel;
import io.grpc.ManagedChannelBuilder;
import io.grpc.Server;
import io.grpc.inprocess.InProcessChannelBuilder;
import io.grpc.inprocess.InProcessServerBuilder;
import io.grpc.stub.StreamObserver;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;

import java.io.IOException;
import java.net.ServerSocket;
import java.net.Socket;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

// A cluster that does not answer must cost at most the deadline, a cluster with no current channel
// must be skipped, and the clusters that do answer must still be counted.
@Timeout(30)
class ClusterFanoutDeadlineTest {
    private static final Duration DEADLINE = Duration.ofSeconds(1);
    private static final long MAX_ELAPSED_MS = 5000;

    private final List<Server> servers = new ArrayList<>();
    private final List<ManagedChannel> openChannels = new ArrayList<>();
    private final List<Socket> acceptedSockets = Collections.synchronizedList(new ArrayList<>());
    private final ClusterRepository clusterRepository = mock(ClusterRepository.class);
    private final ClusterChannels channels = new ClusterChannels();
    private ServerSocket silentSocket;

    @BeforeEach
    void setUp() throws Exception {
        // Answers the RPC never: the stream is open, the reply never comes.
        channels.register(cluster(1L, "silent"), inProcessChannel(new containerServiceGrpc.containerServiceImplBase() {
            @Override
            public void getConnectedUsersByCourseIdMap(Empty request,
                    StreamObserver<ConnectedUsersByCourseIdMapResponse> out) {
                // never answers
            }

            @Override
            public void getCourseIdsByUser(Empty request, StreamObserver<CourseIdsByUserIdMapResponse> out) {
                // never answers
            }
        }));
        // Accepts TCP and never writes: HTTP/2 setup never completes, so the call never gets a
        // transport, as with the unreachable Go API of the incident.
        silentSocket = new ServerSocket(0);
        Thread acceptor = new Thread(() -> {
            try {
                while (!silentSocket.isClosed()) {
                    acceptedSockets.add(silentSocket.accept());
                }
            } catch (IOException closed) {
                // test over
            }
        });
        acceptor.setDaemon(true);
        acceptor.start();
        ManagedChannel noTransport = ManagedChannelBuilder
                .forAddress("127.0.0.1", silentSocket.getLocalPort()).usePlaintext().build();
        openChannels.add(noTransport);
        channels.register(cluster(2L, "no-transport"), noTransport);
        channels.register(cluster(3L, "live"), inProcessChannel(new containerServiceGrpc.containerServiceImplBase() {
            @Override
            public void getConnectedUsersByCourseIdMap(Empty request,
                    StreamObserver<ConnectedUsersByCourseIdMapResponse> out) {
                out.onNext(ConnectedUsersByCourseIdMapResponse.newBuilder()
                        .putConnectedUsersByCourseIdMap("56", 3).build());
                out.onCompleted();
            }

            @Override
            public void getCourseIdsByUser(Empty request, StreamObserver<CourseIdsByUserIdMapResponse> out) {
                out.onNext(CourseIdsByUserIdMapResponse.newBuilder()
                        .putCourseIdsByUserIdMap("14", CourseIds.newBuilder().addCourseIds("56").build())
                        .build());
                out.onCompleted();
            }
        }));
    }

    @AfterEach
    void tearDown() throws IOException {
        openChannels.forEach(ManagedChannel::shutdownNow);
        servers.forEach(Server::shutdownNow);
        silentSocket.close();
        synchronized (acceptedSockets) {
            for (Socket socket : acceptedSockets) {
                socket.close();
            }
        }
    }

    @Test
    void connectedUsersSkipAClusterThatNeverAnswers() {
        assertConnectedUsersSkip(cluster(1L, "silent"));
    }

    @Test
    void connectedUsersSkipAClusterThatNeverGetsATransport() {
        assertConnectedUsersSkip(cluster(2L, "no-transport"));
    }

    @Test
    void connectedUsersSkipAClusterWithNoCurrentChannel() {
        assertConnectedUsersSkip(cluster(4L, "created-since-startup"));
    }

    @Test
    void courseIdsByUserSkipAClusterThatNeverAnswers() {
        assertCourseIdsByUserSkip(cluster(1L, "silent"));
    }

    @Test
    void courseIdsByUserSkipAClusterThatNeverGetsATransport() {
        assertCourseIdsByUserSkip(cluster(2L, "no-transport"));
    }

    @Test
    void courseIdsByUserSkipAClusterWithNoCurrentChannel() {
        assertCourseIdsByUserSkip(cluster(4L, "created-since-startup"));
    }

    @Test
    void aDeadlineBelowOneMillisecondIsRefusedAtStartup() {
        assertThatThrownBy(() -> new ConnectedUsersByCourseIdMapService(channels, clusterRepository, Duration.ZERO))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("go.app.fanout-deadline");
        assertThatThrownBy(() -> new CourseIdsByUserService(channels, clusterRepository, Duration.ofNanos(500)))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("go.app.fanout-deadline");
    }

    private void assertConnectedUsersSkip(Cluster failing) {
        when(clusterRepository.findAll()).thenReturn(List.of(failing, cluster(3L, "live")));
        ConnectedUsersByCourseIdMapService service =
                new ConnectedUsersByCourseIdMapService(channels, clusterRepository, DEADLINE);

        long start = System.nanoTime();
        Map<String, Integer> result = service.getConnectedUsers();
        long elapsedMs = (System.nanoTime() - start) / 1_000_000;

        assertThat(result).containsExactly(Map.entry("56", 3));
        assertThat(elapsedMs).isLessThan(MAX_ELAPSED_MS);
    }

    private void assertCourseIdsByUserSkip(Cluster failing) {
        when(clusterRepository.findAll()).thenReturn(List.of(failing, cluster(3L, "live")));
        CourseIdsByUserService service = new CourseIdsByUserService(channels, clusterRepository, DEADLINE);

        long start = System.nanoTime();
        Map<String, List<String>> result = service.getCourseIdsByUser();
        long elapsedMs = (System.nanoTime() - start) / 1_000_000;

        assertThat(result).containsExactly(Map.entry("14", List.of("56")));
        assertThat(elapsedMs).isLessThan(MAX_ELAPSED_MS);
    }

    private ManagedChannel inProcessChannel(containerServiceGrpc.containerServiceImplBase impl) throws Exception {
        String name = "fanout-" + UUID.randomUUID();
        servers.add(InProcessServerBuilder.forName(name).directExecutor().addService(impl).build().start());
        ManagedChannel channel = InProcessChannelBuilder.forName(name).directExecutor().build();
        openChannels.add(channel);
        return channel;
    }

    private static Cluster cluster(long id, String name) {
        return new Cluster().setId(id).setName(name).setGoAddress("go").setGoPort(50000);
    }
}
