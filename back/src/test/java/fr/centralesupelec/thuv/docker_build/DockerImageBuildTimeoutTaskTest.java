package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.core.annotation.AnnotatedElementUtils;
import org.springframework.stereotype.Component;
import org.springframework.scheduling.annotation.Scheduled;

import java.io.IOException;
import java.lang.reflect.Constructor;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.time.LocalDateTime;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

// A build in progress for more than the timeout (3 hours by default, a property) is stopped by the
// back with no user action: the container is killed and the build is marked failed, the same way a
// user's stop does it, so a new build can start.
class DockerImageBuildTimeoutTaskTest {
    private static final long THREE_HOURS_IN_MILLISECONDS = Duration.ofHours(3).toMillis();
    private static final LocalDateTime NOW = LocalDateTime.of(2026, 10, 19, 12, 0);

    private final DockerImageBuildRepository repository = mock(DockerImageBuildRepository.class);
    private final DockerImageBuildStopService stopService = mock(DockerImageBuildStopService.class);

    @Test
    void everyBuildInProgressSinceMoreThanTheTimeoutIsStoppedWithAReason() {
        DockerImageBuild first = build(1L);
        DockerImageBuild second = build(2L);
        when(repository.findByStatusAndCreatedOnBefore(any(), any())).thenReturn(List.of(first, second));
        DockerImageBuildTimeoutTask task = new DockerImageBuildTimeoutTask(
                repository, stopService, THREE_HOURS_IN_MILLISECONDS);

        int stopped = task.failTimedOutBuilds(NOW);

        assertThat(stopped).isEqualTo(2);
        ArgumentCaptor<String> reason = ArgumentCaptor.forClass(String.class);
        verify(stopService).stopBuild(eq(first), reason.capture());
        assertThat(reason.getValue()).isNotBlank();
        verify(stopService).stopBuild(eq(second), anyString());
    }

    @Test
    void theCutoffIsNowMinusTheConfiguredTimeout() {
        when(repository.findByStatusAndCreatedOnBefore(any(), any())).thenReturn(List.of());

        new DockerImageBuildTimeoutTask(repository, stopService, THREE_HOURS_IN_MILLISECONDS)
                .failTimedOutBuilds(NOW);
        verify(repository).findByStatusAndCreatedOnBefore(BuildStatus.BUILDING, NOW.minusHours(3));

        new DockerImageBuildTimeoutTask(repository, stopService, Duration.ofHours(1).toMillis())
                .failTimedOutBuilds(NOW);
        verify(repository).findByStatusAndCreatedOnBefore(BuildStatus.BUILDING, NOW.minusHours(1));
        verify(stopService, never()).stopBuild(any(), any());
    }

    @Test
    void aBuildThatCannotBeStoppedDoesNotKeepTheOthersFromBeingStopped() {
        DockerImageBuild first = build(1L);
        DockerImageBuild second = build(2L);
        when(repository.findByStatusAndCreatedOnBefore(any(), any())).thenReturn(List.of(first, second));
        doThrow(new IllegalStateException("database unavailable")).when(stopService).stopBuild(eq(first), any());
        DockerImageBuildTimeoutTask task = new DockerImageBuildTimeoutTask(
                repository, stopService, THREE_HOURS_IN_MILLISECONDS);

        int stopped = task.failTimedOutBuilds(NOW);

        assertThat(stopped).isEqualTo(1);
        verify(stopService).stopBuild(eq(second), anyString());
    }

    @Test
    void theScheduledRunChecksAgainstTheCurrentTime() throws NoSuchMethodException {
        when(repository.findByStatusAndCreatedOnBefore(any(), any())).thenReturn(List.of());
        DockerImageBuildTimeoutTask task = new DockerImageBuildTimeoutTask(
                repository, stopService, THREE_HOURS_IN_MILLISECONDS);
        LocalDateTime before = LocalDateTime.now();

        task.run();

        LocalDateTime after = LocalDateTime.now();
        ArgumentCaptor<LocalDateTime> cutoff = ArgumentCaptor.forClass(LocalDateTime.class);
        verify(repository).findByStatusAndCreatedOnBefore(eq(BuildStatus.BUILDING), cutoff.capture());
        assertThat(cutoff.getValue()).isBetween(before.minusHours(3), after.minusHours(3));

        Scheduled scheduled = DockerImageBuildTimeoutTask.class.getMethod("run").getAnnotation(Scheduled.class);
        assertThat(scheduled).as("run() is @Scheduled").isNotNull();
        assertThat(scheduled.fixedRateString()).contains("docker_image_build_timeout_check_in_milliseconds");
    }

    @Test
    void theTimeoutIsAPropertyThatDefaultsToThreeHours() throws IOException {
        Constructor<?> constructor = DockerImageBuildTimeoutTask.class.getConstructors()[0];
        Value value = constructor.getParameters()[2].getAnnotation(Value.class);

        assertThat(value).as("the timeout parameter has @Value").isNotNull();
        assertThat(value.value()).isEqualTo("${docker_image_build_timeout_in_milliseconds:10800000}");
        String properties = Files.readString(Path.of("src/main/resources/application.properties"));
        assertThat(properties).containsPattern("(?m)^docker_image_build_timeout_in_milliseconds\\s*=\\s*10800000\\s*$");
        assertThat(properties).containsPattern("(?m)^docker_image_build_timeout_check_in_milliseconds\\s*=");
    }

    @Test
    void theTaskIsASpringBean() {
        assertThat(AnnotatedElementUtils.hasAnnotation(DockerImageBuildTimeoutTask.class, Component.class)).isTrue();
    }

    @Test
    void theChangelogAddsCreatedOnToTheBuildsAndBackfillsIt() throws IOException {
        Path changelogs = Path.of("src/main/resources/dbschema");
        assertThat(Files.readString(changelogs.resolve("master.xml")))
                .contains("changelogs/56.add_created_on_to_docker_image_build.yml");
        String changelog = Files.readString(changelogs.resolve("changelogs/56.add_created_on_to_docker_image_build.yml"));
        assertThat(changelog).contains("docker_image_build").contains("created_on").contains("updated_on");
    }

    private static DockerImageBuild build(Long id) {
        DockerImageBuild build = new DockerImageBuild().setStatus(BuildStatus.BUILDING);
        build.setId(id);
        return build;
    }
}
