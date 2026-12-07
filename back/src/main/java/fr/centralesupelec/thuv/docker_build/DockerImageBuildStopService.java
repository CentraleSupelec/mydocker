package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.gRPC.StopDockerImageBuildRequest;
import fr.centralesupelec.gRPC.StopDockerImageBuildResponse;
import fr.centralesupelec.gRPC.containerServiceGrpc;
import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import fr.centralesupelec.thuv.service.DockerImageBuildStatusLock;
import io.grpc.ManagedChannel;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Service;

import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * Stops a build: kills its build container through the Go API of the build's cluster, then marks
 * the build failed. Marking the build failed never depends on the kill having worked.
 */
@Service
public class DockerImageBuildStopService {
    private static final Logger logger = LoggerFactory.getLogger(DockerImageBuildStopService.class);
    private static final long STOP_CALL_DEADLINE_SECONDS = 10;
    private final Map<String, ManagedChannel> channels;
    private final DockerImageBuildRepository dockerImageBuildRepository;

    public DockerImageBuildStopService(
        Map<String, ManagedChannel> channels,
        DockerImageBuildRepository dockerImageBuildRepository
    ) {
        this.channels = channels;
        this.dockerImageBuildRepository = dockerImageBuildRepository;
    }

    public void stopBuild(DockerImageBuild build, String reason) {
        if (build.getStatus() != BuildStatus.BUILDING) {
            return;
        }
        if (build.getCluster() != null) {
            killBuildContainer(build);
        }
        // Not held during the call: an answer of the Go API being saved finishes first, later ones see ERROR.
        synchronized (DockerImageBuildStatusLock.MONITOR) {
            build
                    .setStatus(BuildStatus.ERROR)
                    .setBuildErrors(reason);
            dockerImageBuildRepository.saveAndFlush(build);
        }
    }

    // Any failure is logged and swallowed: the build is marked failed anyway.
    private void killBuildContainer(DockerImageBuild build) {
        try {
            ManagedChannel channel = channels.get(build.getCluster().getName());
            if (channel == null) {
                logger.error("No channel for cluster " + build.getCluster().getName()
                        + ", cannot stop build " + build.getId());
                return;
            }
            StopDockerImageBuildResponse response = containerServiceGrpc.newBlockingStub(channel)
                    .withDeadlineAfter(STOP_CALL_DEADLINE_SECONDS, TimeUnit.SECONDS)
                    .stopDockerImageBuild(
                            StopDockerImageBuildRequest.newBuilder()
                                    .setBuildId(String.valueOf(build.getId()))
                                    .build()
                    );
            if (!response.getError().isEmpty()) {
                logger.error("Error while stopping build " + build.getId() + ": " + response.getError());
            }
        } catch (RuntimeException e) {
            logger.error("Error while stopping build " + build.getId() + ": " + e);
        }
    }
}
