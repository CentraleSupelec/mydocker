package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImage;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import org.junit.jupiter.api.Test;
import org.springframework.core.annotation.AnnotatedElementUtils;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.security.access.prepost.PreAuthorize;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestMethod;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

import java.lang.reflect.Method;
import java.util.Optional;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

// POST /images/{id}/build/{buildId}/stop: whoever may launch a build on the image may stop the
// build in progress. The controller is built by hand, no Spring context: the permission is the
// @PreAuthorize on the method, pinned here, and what the method does is called directly.
class DockerImageBuildStopControllerTest {
    private final DockerImageBuildRepository repository = mock(DockerImageBuildRepository.class);
    private final DockerImageBuildStopService stopService = mock(DockerImageBuildStopService.class);
    private final DockerImageBuildStopController controller =
            new DockerImageBuildStopController(repository, stopService);

    @Test
    void aBuildInProgressOfTheImageIsStoppedAndTheAnswerIs200WithNoBody() {
        DockerImage image = image(7L);
        DockerImageBuild build = build(42L, image, BuildStatus.BUILDING);
        when(repository.findById(42L)).thenReturn(Optional.of(build));

        ResponseEntity<?> response = controller.stopDockerImageBuild(image, 42L);

        assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
        assertThat(response.getBody()).isNull();
        verify(stopService).stopBuild(eq(build), anyString());
    }

    @Test
    void aBuildOfAnotherImageOrAnUnknownBuildIsNotFoundAndNothingIsStopped() {
        DockerImage image = image(7L);
        when(repository.findById(42L)).thenReturn(Optional.of(build(42L, image(8L), BuildStatus.BUILDING)));
        when(repository.findById(99L)).thenReturn(Optional.empty());

        for (Long buildId : new Long[] {42L, 99L}) {
            assertThatThrownBy(() -> controller.stopDockerImageBuild(image, buildId))
                    .isInstanceOfSatisfying(ResponseStatusException.class,
                            e -> assertThat(e.getStatusCode()).isEqualTo(HttpStatus.NOT_FOUND));
        }
        verifyNoInteractions(stopService);
    }

    @Test
    void aBuildThatIsNotInProgressIsAConflictAndItsStatusIsNotChanged() {
        DockerImage image = image(7L);
        for (BuildStatus status : new BuildStatus[] {BuildStatus.OK, BuildStatus.ERROR}) {
            DockerImageBuild build = build(42L, image, status);
            when(repository.findById(42L)).thenReturn(Optional.of(build));

            assertThatThrownBy(() -> controller.stopDockerImageBuild(image, 42L))
                    .isInstanceOfSatisfying(ResponseStatusException.class,
                            e -> assertThat(e.getStatusCode()).isEqualTo(HttpStatus.CONFLICT));
            assertThat(build.getStatus()).isEqualTo(status);
        }
        verifyNoInteractions(stopService);
    }

    @Test
    void theRouteAndThePermissionAreTheOnesOfLaunchingABuild() throws NoSuchMethodException {
        assertThat(AnnotatedElementUtils.hasAnnotation(DockerImageBuildStopController.class, RestController.class))
                .isTrue();
        RequestMapping onClass = AnnotatedElementUtils.findMergedAnnotation(
                DockerImageBuildStopController.class, RequestMapping.class);
        assertThat(onClass).as("class mapping").isNotNull();
        assertThat(onClass.value()).containsExactly("/images");

        Method method = DockerImageBuildStopController.class
                .getMethod("stopDockerImageBuild", DockerImage.class, Long.class);
        RequestMapping mapping = AnnotatedElementUtils.findMergedAnnotation(method, RequestMapping.class);
        assertThat(mapping).as("method mapping").isNotNull();
        assertThat(mapping.method()).containsExactly(RequestMethod.POST);
        assertThat(mapping.value()).containsExactly("/{id}/build/{buildId}/stop");

        PreAuthorize permission = method.getAnnotation(PreAuthorize.class);
        assertThat(permission).as("@PreAuthorize").isNotNull();
        // The permission to launch a build (DockerImageController.buildDockerImage), unchanged.
        assertThat(permission.value()).isEqualTo("@dockerImagePermissionService.canEdit(#dockerImage)");
        assertThat(method.getParameters()[0].getAnnotation(PathVariable.class).value()).isEqualTo("id");
        assertThat(method.getParameters()[1].getAnnotation(PathVariable.class).value()).isEqualTo("buildId");
    }

    private static DockerImage image(Long id) {
        DockerImage image = new DockerImage();
        image.setId(id);
        return image;
    }

    private static DockerImageBuild build(Long id, DockerImage image, BuildStatus status) {
        DockerImageBuild build = new DockerImageBuild().setStatus(status).setDockerImage(image);
        build.setId(id);
        return build;
    }
}
