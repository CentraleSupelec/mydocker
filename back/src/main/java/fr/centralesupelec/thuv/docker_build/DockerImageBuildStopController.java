package fr.centralesupelec.thuv.docker_build;

import fr.centralesupelec.thuv.docker_build.model.BuildStatus;
import fr.centralesupelec.thuv.docker_build.model.DockerImage;
import fr.centralesupelec.thuv.docker_build.model.DockerImageBuild;
import fr.centralesupelec.thuv.docker_build.repository.DockerImageBuildRepository;
import lombok.RequiredArgsConstructor;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.security.access.prepost.PreAuthorize;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

import java.util.Objects;

@RestController
@RequestMapping("/images")
@RequiredArgsConstructor
public class DockerImageBuildStopController {
    private static final String STOP_REASON = "Build stopped by a user.";
    private final DockerImageBuildRepository dockerImageBuildRepository;
    private final DockerImageBuildStopService dockerImageBuildStopService;

    @PreAuthorize("@dockerImagePermissionService.canEdit(#dockerImage)")
    @PostMapping("/{id}/build/{buildId}/stop")
    public ResponseEntity<?> stopDockerImageBuild(
            @PathVariable("id") DockerImage dockerImage,
            @PathVariable("buildId") Long buildId
    ) {
        DockerImageBuild build = dockerImageBuildRepository.findById(buildId)
                .filter(b -> b.getDockerImage() != null
                        && Objects.equals(b.getDockerImage().getId(), dockerImage.getId()))
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Build not found"));
        if (build.getStatus() != BuildStatus.BUILDING) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "Build is not in progress");
        }
        dockerImageBuildStopService.stopBuild(build, STOP_REASON);
        return ResponseEntity.ok().build();
    }
}
