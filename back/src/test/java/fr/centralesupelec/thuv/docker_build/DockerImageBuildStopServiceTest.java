package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.gRPC.StopDockerImageBuildRequest;
import fr.centralesupelec.gRPC.StopDockerImageBuildResponse;
import fr.centralesupelec.gRPC.containerServiceGrpc;
import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import fr.centralesupelec.thuv.model.Cluster;
import io.grpc.ManagedChannel;
import io.grpc.Server;
import io.grpc.inprocess.InProcessChannelBuilder;
import io.grpc.inprocess.InProcessServerBuilder;
import io.grpc.stub.StreamObserver;
import org.springframework.core.annotation.AnnotatedElementUtils;
import org.springframework.stereotype.Component;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.atomic.AtomicReference;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;

// Stopping a build kills its build container through the Go API of the build's cluster, then marks
// the build failed. The Go API is a real gRPC server over an in-process channel, so what the back
// sends and how it reads the answer is the wire contract (stopDockerImageBuild, buildId, stopped,
// error). Marking the build failed does not depend on the kill having worked.
class DockerImageBuildStopServiceTest {
    private static final String REASON = "Build stopped by a user.";

    private final DockerImageBuildRepository repository = mock(DockerImageBuildRepository.class);
    private FakeGoApi goApiA;
    private FakeGoApi goApiB;
    private Server serverA;
    private Server serverB;
    private ManagedChannel channelA;
    private ManagedChannel channelB;
    private ManagedChannel channelDown;
    private DockerImageBuildStopService service;

    @BeforeEach
    void setUp() throws IOException {
        goApiA = new FakeGoApi();
        goApiB = new FakeGoApi();
        serverA = InProcessServerBuilder.forName("stop-build-cluster-a").directExecutor().addService(goApiA).build().start();
        serverB = InProcessServerBuilder.forName("stop-build-cluster-b").directExecutor().addService(goApiB).build().start();
        channelA = InProcessChannelBuilder.forName("stop-build-cluster-a").directExecutor().build();
        channelB = InProcessChannelBuilder.forName("stop-build-cluster-b").directExecutor().build();
        // Cluster "down": its Go API cannot be reached, no server listens on that channel name.
        channelDown = InProcessChannelBuilder.forName("stop-build-nobody-listens").directExecutor().build();
        service = new DockerImageBuildStopService(
                Map.of("a", channelA, "b", channelB, "down", channelDown),
                repository
        );
    }

    @AfterEach
    void tearDown() {
        channelA.shutdownNow();
        channelB.shutdownNow();
        channelDown.shutdownNow();
        serverA.shutdownNow();
        serverB.shutdownNow();
    }

    @Test
    void theBuildContainerIsKilledThroughTheGoApiOfTheClusterOfTheBuild() {
        goApiA.answer(StopDockerImageBuildResponse.newBuilder().setBuildId("42").setStopped(true).build());
        DockerImageBuild build = buildOn("a", 42L, BuildStatus.BUILDING);

        service.stopBuild(build, REASON);

        assertThat(goApiA.requests).extracting(StopDockerImageBuildRequest::getBuildId).containsExactly("42");
        assertThat(goApiB.requests).isEmpty();
        assertThat(build.getStatus()).isEqualTo(BuildStatus.ERROR);
        verify(repository).saveAndFlush(build);
        assertThat(AnnotatedElementUtils.hasAnnotation(DockerImageBuildStopService.class, Component.class))
                .as("the stop service is a Spring bean").isTrue();
    }

    @Test
    void theContainerIsKilledBeforeTheBuildIsMarkedFailed() {
        AtomicReference<BuildStatus> statusSeenByTheGoApi = new AtomicReference<>();
        DockerImageBuild build = buildOn("a", 42L, BuildStatus.BUILDING);
        goApiA.answer(StopDockerImageBuildResponse.newBuilder().setBuildId("42").setStopped(true).build());
        goApiA.onRequest(() -> statusSeenByTheGoApi.set(build.getStatus()));

        service.stopBuild(build, REASON);

        assertThat(statusSeenByTheGoApi.get()).isEqualTo(BuildStatus.BUILDING);
        verify(repository).saveAndFlush(build);
        assertThat(build.getStatus()).isEqualTo(BuildStatus.ERROR);
    }

    @Test
    void aBuildIsMarkedFailedWithNoExceptionWhateverTheGoApiAnswersOrDoesNot() {
        // The container no longer exists (stopped=false), Docker failed to remove it (error field), the
        // Go API cannot be reached: three builds, each ends ERROR and saved, and nothing is thrown.
        goApiA.answer(StopDockerImageBuildResponse.newBuilder().setBuildId("42").setStopped(false).build());
        DockerImageBuild gone = buildOn("a", 42L, BuildStatus.BUILDING);
        assertThatCode(() -> service.stopBuild(gone, REASON)).doesNotThrowAnyException();

        goApiA.answer(StopDockerImageBuildResponse.newBuilder()
                .setBuildId("43").setStopped(false).setError("daemon unreachable").build());
        DockerImageBuild refused = buildOn("a", 43L, BuildStatus.BUILDING);
        assertThatCode(() -> service.stopBuild(refused, REASON)).doesNotThrowAnyException();

        DockerImageBuild unreachable = buildOn("down", 44L, BuildStatus.BUILDING);
        assertThatCode(() -> service.stopBuild(unreachable, REASON)).doesNotThrowAnyException();

        for (DockerImageBuild build : new DockerImageBuild[] {gone, refused, unreachable}) {
            assertThat(build.getStatus()).as("build " + build.getId()).isEqualTo(BuildStatus.ERROR);
            verify(repository).saveAndFlush(build);
        }
    }

    @Test
    void aBuildWithNoClusterIsMarkedFailedWithoutAnyCall() {
        DockerImageBuild build = new DockerImageBuild().setStatus(BuildStatus.BUILDING);
        build.setId(42L);

        assertThatCode(() -> service.stopBuild(build, REASON)).doesNotThrowAnyException();

        assertThat(build.getStatus()).isEqualTo(BuildStatus.ERROR);
        assertThat(goApiA.requests).isEmpty();
        assertThat(goApiB.requests).isEmpty();
        verify(repository).saveAndFlush(build);
    }

    @Test
    void theFailedBuildCarriesTheReasonInItsBuildErrors() {
        goApiA.answer(StopDockerImageBuildResponse.newBuilder().setBuildId("42").setStopped(true).build());
        DockerImageBuild build = buildOn("a", 42L, BuildStatus.BUILDING);

        service.stopBuild(build, REASON);

        assertThat(build.getBuildErrors()).isEqualTo(REASON);
    }

    @Test
    void aBuildThatIsNotInProgressIsLeftAloneAndNothingIsSent() {
        DockerImageBuild done = buildOn("a", 42L, BuildStatus.OK);
        DockerImageBuild failed = buildOn("a", 43L, BuildStatus.ERROR);

        service.stopBuild(done, REASON);
        service.stopBuild(failed, REASON);

        assertThat(done.getStatus()).isEqualTo(BuildStatus.OK);
        assertThat(failed.getStatus()).isEqualTo(BuildStatus.ERROR);
        assertThat(goApiA.requests).isEmpty();
        verifyNoInteractions(repository);
    }

    private static DockerImageBuild buildOn(String clusterName, Long id, BuildStatus status) {
        Cluster cluster = new Cluster();
        cluster.setName(clusterName);
        DockerImageBuild build = new DockerImageBuild().setStatus(status).setCluster(cluster);
        build.setId(id);
        return build;
    }

    // A Go API that records what it is asked and answers with what the test set.
    private static class FakeGoApi extends containerServiceGrpc.containerServiceImplBase {
        final List<StopDockerImageBuildRequest> requests = new CopyOnWriteArrayList<>();
        private volatile StopDockerImageBuildResponse response = StopDockerImageBuildResponse.getDefaultInstance();
        private volatile Runnable onRequest = () -> { };

        void answer(StopDockerImageBuildResponse response) {
            this.response = response;
        }

        void onRequest(Runnable onRequest) {
            this.onRequest = onRequest;
        }

        @Override
        public void stopDockerImageBuild(
                StopDockerImageBuildRequest request,
                StreamObserver<StopDockerImageBuildResponse> responseObserver
        ) {
            requests.add(request);
            onRequest.run();
            responseObserver.onNext(response);
            responseObserver.onCompleted();
        }
    }
}
