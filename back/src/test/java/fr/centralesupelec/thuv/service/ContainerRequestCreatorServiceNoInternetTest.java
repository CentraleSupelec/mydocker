package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.ContainerRequest;
import fr.centralesupelec.thuv.mappers.PortToGrpcRequestPortMapper;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.StorageBackend;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.ComputeTypeRepository;
import fr.centralesupelec.thuv.repository.PathRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

class ContainerRequestCreatorServiceNoInternetTest {

    private static ContainerRequest createRequest(boolean noInternet) {
        PathRepository pathRepository = mock(PathRepository.class);
        when(pathRepository.findAll()).thenReturn(List.of());
        UserCourseRepository userCourseRepository = mock(UserCourseRepository.class);
        when(userCourseRepository.findByUserIdAndCourseId(any(), any())).thenReturn(Optional.empty());
        CourseInfraRequestService courseInfraRequestService = mock(CourseInfraRequestService.class);
        when(courseInfraRequestService.getCourseInfra(anyString())).thenReturn(false);

        ContainerRequestCreatorService service = new ContainerRequestCreatorService(
                mock(PortToGrpcRequestPortMapper.class),
                userCourseRepository,
                mock(ContainerUtilsService.class),
                mock(ComputeTypeRepository.class),
                courseInfraRequestService,
                pathRepository
        );

        ComputeType computeType = new ComputeType();
        computeType.setTechnicalName("owner");
        computeType.setStorageBackend(StorageBackend.NFS);
        Course course = new Course();
        course.setId(25L);
        course.setTitle("course");
        course.setDockerImage("image");
        course.setCommand("");
        course.setComputeType(computeType);
        course.setNoInternet(noInternet);
        User user = new User();
        user.setId(7L);
        user.setUsername("student");

        return service.createRequest(course, user, false, null, null, false);
    }

    @Test
    void sendsNoInternetWhenTheCourseHasIt() {
        assertTrue(createRequest(true).getOptions().getNoInternet());
    }

    @Test
    void leavesInternetOnByDefault() {
        assertFalse(createRequest(false).getOptions().getNoInternet());
    }
}
