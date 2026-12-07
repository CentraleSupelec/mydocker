package fr.centralesupelec.thuv.service.race;

import fr.centralesupelec.gRPC.DockerImageResponse;
import fr.centralesupelec.thuv.docker_build.DockerImageBuildStopService;
import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.service.DockerImageResponseStreamObserver;
import org.junit.jupiter.api.Test;

import java.util.Map;
import java.util.Optional;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

// An answer of the Go API that read the build while it was still BUILDING must not overwrite a
// stop saved in the meantime. The repository plays the database: each read returns a fresh copy
// of the stored row, as JPA does across transactions. Same simple name as the observer test in
// the parent package so the declared test command selects it.
class DockerImageResponseStreamObserverTest {
    private static final String REASON = "Build stopped by a user.";
    private static final String OBSERVER_THREAD = "go-api-answer";

    private final DockerImageBuildRepository repository = mock(DockerImageBuildRepository.class);
    private final AtomicReference<DockerImageBuild> row = new AtomicReference<>(copy(building()));
    private final CountDownLatch answerIsSaving = new CountDownLatch(1);
    private final CountDownLatch letTheAnswerSave = new CountDownLatch(1);

    @Test
    void aStopSavedWhileALateAnswerIsBeingSavedIsNotOverwritten() throws InterruptedException {
        when(repository.findById(42L)).thenAnswer(invocation -> Optional.of(copy(row.get())));
        doAnswer(invocation -> {
            if (Thread.currentThread().getName().equals(OBSERVER_THREAD)) {
                answerIsSaving.countDown();
                letTheAnswerSave.await(5, TimeUnit.SECONDS);
            }
            row.set(copy(invocation.getArgument(0)));
            return invocation.getArgument(0);
        }).when(repository).saveAndFlush(any());

        DockerImageResponseStreamObserver observer = new DockerImageResponseStreamObserver(repository, new Cluster());
        DockerImageBuildStopService stopService = new DockerImageBuildStopService(Map.of(), repository);

        Thread answer = new Thread(() -> observer.onNext(DockerImageResponse.newBuilder()
                .setBuildId("42")
                .setStatus(DockerImageResponse.Status.BUILDING)
                .setLogs("late logs")
                .build()), OBSERVER_THREAD);
        answer.start();
        assertThat(answerIsSaving.await(5, TimeUnit.SECONDS)).as("the answer reached its save").isTrue();

        // The stop loaded the build as BUILDING too (the controller checked it) and has no cluster.
        Thread stop = new Thread(() -> stopService.stopBuild(building(), REASON), "stop");
        stop.start();
        stop.join(300);
        letTheAnswerSave.countDown();
        answer.join(5000);
        stop.join(5000);

        assertThat(row.get().getStatus()).isEqualTo(BuildStatus.ERROR);
        assertThat(row.get().getBuildErrors()).isEqualTo(REASON);
    }

    private static DockerImageBuild building() {
        DockerImageBuild build = new DockerImageBuild().setStatus(BuildStatus.BUILDING);
        build.setId(42L);
        return build;
    }

    private static DockerImageBuild copy(DockerImageBuild source) {
        DockerImageBuild copy = new DockerImageBuild()
                .setStatus(source.getStatus())
                .setBuildErrors(source.getBuildErrors())
                .setLogs(source.getLogs());
        copy.setId(source.getId());
        return copy;
    }
}
