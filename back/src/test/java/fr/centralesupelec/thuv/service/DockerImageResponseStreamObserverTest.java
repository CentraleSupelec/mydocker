package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.DockerImageResponse;
import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import fr.centralesupelec.thuv.model.Cluster;
import org.junit.jupiter.api.Test;

import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

// The Go API keeps answering for a build after the back has stopped it (a late BUILDING with logs,
// or the ERROR of the killed worker). A build that is no longer in progress is final: those
// answers must not bring it back to "in progress" or overwrite its status.
class DockerImageResponseStreamObserverTest {
    private final DockerImageBuildRepository repository = mock(DockerImageBuildRepository.class);
    private final DockerImageResponseStreamObserver observer =
            new DockerImageResponseStreamObserver(repository, new Cluster());

    @Test
    void aLateAnswerDoesNotChangeABuildThatWasStopped() {
        DockerImageBuild stopped = build(BuildStatus.ERROR, "Build stopped by a user.");
        when(repository.findById(42L)).thenReturn(Optional.of(stopped));

        observer.onNext(answer(DockerImageResponse.Status.BUILDING, "late logs", ""));
        assertThat(stopped.getStatus()).isEqualTo(BuildStatus.ERROR);
        observer.onNext(answer(DockerImageResponse.Status.DONE, "", ""));
        assertThat(stopped.getStatus()).isEqualTo(BuildStatus.ERROR);
        observer.onNext(answer(DockerImageResponse.Status.ERROR, "", "Got an error while building image"));

        assertThat(stopped.getStatus()).isEqualTo(BuildStatus.ERROR);
        assertThat(stopped.getBuildErrors()).isEqualTo("Build stopped by a user.");
        assertThat(stopped.getLogs()).isNull();
        verify(repository, never()).saveAndFlush(any());
    }

    @Test
    void aBuildInProgressStillFollowsTheAnswersOfTheGoApi() {
        DockerImageBuild building = build(BuildStatus.BUILDING, null);
        when(repository.findById(42L)).thenReturn(Optional.of(building));

        observer.onNext(answer(DockerImageResponse.Status.BUILDING, "step 1", ""));
        assertThat(building.getStatus()).isEqualTo(BuildStatus.BUILDING);
        assertThat(building.getLogs()).isEqualTo("step 1");

        observer.onNext(answer(DockerImageResponse.Status.DONE, "", ""));
        assertThat(building.getStatus()).isEqualTo(BuildStatus.OK);
        verify(repository, times(2)).saveAndFlush(building);
    }

    private static DockerImageBuild build(BuildStatus status, String buildErrors) {
        DockerImageBuild build = new DockerImageBuild().setStatus(status).setBuildErrors(buildErrors);
        build.setId(42L);
        return build;
    }

    private static DockerImageResponse answer(DockerImageResponse.Status status, String logs, String error) {
        return DockerImageResponse.newBuilder()
                .setBuildId("42")
                .setStatus(status)
                .setLogs(logs)
                .setError(error)
                .build();
    }
}
