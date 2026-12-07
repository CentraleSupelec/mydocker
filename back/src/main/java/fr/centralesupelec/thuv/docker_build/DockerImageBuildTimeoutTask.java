package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Component;

import java.time.Duration;
import java.time.LocalDateTime;

/** Stops the builds that have been in progress for longer than the timeout, with no user action. */
@Component
public class DockerImageBuildTimeoutTask {
    private static final Logger logger = LoggerFactory.getLogger(DockerImageBuildTimeoutTask.class);
    private static final String TIMEOUT_REASON = "Build stopped: in progress for too long.";
    private final DockerImageBuildRepository dockerImageBuildRepository;
    private final DockerImageBuildStopService dockerImageBuildStopService;
    private final Duration timeout;

    public DockerImageBuildTimeoutTask(
        DockerImageBuildRepository dockerImageBuildRepository,
        DockerImageBuildStopService dockerImageBuildStopService,
        @Value("${docker_image_build_timeout_in_milliseconds:10800000}") long timeoutInMilliseconds
    ) {
        this.dockerImageBuildRepository = dockerImageBuildRepository;
        this.dockerImageBuildStopService = dockerImageBuildStopService;
        this.timeout = Duration.ofMillis(timeoutInMilliseconds);
    }

    /** Stops every build in progress that started more than the timeout before now. Returns how many it stopped. */
    public int failTimedOutBuilds(LocalDateTime now) {
        int stopped = 0;
        for (DockerImageBuild build : dockerImageBuildRepository.findByStatusAndCreatedOnBefore(
                BuildStatus.BUILDING, now.minus(timeout))) {
            // One build that cannot be stopped must not keep the others in progress.
            try {
                dockerImageBuildStopService.stopBuild(build, TIMEOUT_REASON);
                stopped++;
            } catch (RuntimeException e) {
                logger.error("Error while stopping timed out build " + build.getId() + ": " + e);
            }
        }
        if (stopped > 0) {
            logger.info("Stopped {} build(s) in progress for more than {}", stopped, timeout);
        }
        return stopped;
    }

    /** The scheduled entry point: failTimedOutBuilds with the current time. */
    @Scheduled(fixedRateString = "${docker_image_build_timeout_check_in_milliseconds:60000}")
    public void run() {
        failTimedOutBuilds(LocalDateTime.now());
    }
}
