package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.thuv.docker_build.mappers.DockerImageCreationAndUpdateMapper;
import fr.centralesupelec.thuv.docker_build.mappers.DockerImageMapper;
import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImage;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageRepository;
import fr.centralesupelec.thuv.docker_build.service.DockerImageListService;
import fr.centralesupelec.thuv.dtos.DockerImageBuildRequestDto;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;

import java.io.IOException;
import java.util.Optional;
import java.util.Set;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

// Guards for "a new build can start right after the stop": a build in progress still refuses a new
// one, and a build that was stopped (failed) no longer does. These pass today and must keep passing.
class DockerImageControllerNewBuildTest {
    private final DockerImageBuildService buildService = mock(DockerImageBuildService.class);
    private final ClusterRepository clusterRepository = mock(ClusterRepository.class);
    private final DockerImageController controller = new DockerImageController(
            mock(DockerImageCreationAndUpdateMapper.class),
            mock(UserRepository.class),
            mock(DockerImageRepository.class),
            mock(DockerImageMapper.class),
            mock(DockerImageBuildRepository.class),
            buildService,
            mock(DockerImageListService.class),
            clusterRepository
    );

    @Test
    void aBuildInProgressStillRefusesANewBuild() throws IOException {
        DockerImage image = imageWithBuild(BuildStatus.BUILDING);

        ResponseEntity<?> response = controller.buildDockerImage(image, request());

        assertThat(response.getStatusCode()).isEqualTo(HttpStatus.FORBIDDEN);
        verify(buildService, never()).requestDockerImageBuild(any(), any(), any());
    }

    @Test
    void aFailedBuildDoesNotKeepANewBuildFromStarting() throws IOException {
        DockerImage image = imageWithBuild(BuildStatus.ERROR);
        Cluster cluster = new Cluster();
        cluster.setName("a");
        when(clusterRepository.findById(1L)).thenReturn(Optional.of(cluster));

        ResponseEntity<?> response = controller.buildDockerImage(image, request());

        assertThat(response.getStatusCode()).isEqualTo(HttpStatus.OK);
        verify(buildService).requestDockerImageBuild(any(), any(), any());
    }

    private static DockerImageBuildRequestDto request() {
        DockerImageBuildRequestDto dto = new DockerImageBuildRequestDto();
        dto.setClusterId(1L);
        return dto;
    }

    private static DockerImage imageWithBuild(BuildStatus status) {
        DockerImage image = new DockerImage();
        image.setId(7L);
        image.setName("my-image");
        image.setBuilds(Set.of(new DockerImageBuild().setStatus(status)));
        return image;
    }
}
