package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.ContainerRequest;
import fr.centralesupelec.thuv.activity_logging.services.ActivityLogger;
import fr.centralesupelec.thuv.autoscaling.service.InitAutoscalingService;
import fr.centralesupelec.thuv.dtos.ContainerDto;
import fr.centralesupelec.thuv.dtos.ContainerStatusDto;
import fr.centralesupelec.thuv.mappers.GrpcResponsePortToContainerPortDtoMapper;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.storage.ContainerStorage;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.LocalDateTime;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * The student's page polls before Go answers a start. A final status the page never read, left by
 * an earlier start, must not be served as the answer to the new one.
 */
class RequestContainerServiceStartTest {
    private static final String USER_ID = "1";
    private static final String COURSE_ID = "2";

    private ContainerStorage containerStorage;
    private RequestContainerService service;

    @BeforeEach
    void setUp() {
        containerStorage = new ContainerStorage(mock(ActivityLogger.class));
        CourseRepository courseRepository = mock(CourseRepository.class);
        // Unknown course: the start stops before any gRPC call, after the storage step under test.
        when(courseRepository.findById(anyLong())).thenReturn(Optional.empty());
        service = new RequestContainerService(
                new HashMap<>(),
                mock(ActivityLogger.class),
                courseRepository,
                mock(ClusterRepository.class),
                mock(GrpcResponsePortToContainerPortDtoMapper.class),
                mock(UserCourseRepository.class),
                mock(ContainerStatusConfigureService.class),
                containerStorage,
                mock(InitAutoscalingService.class),
                mock(ShutdownContainerService.class)
        );
    }

    @Test
    void aNewStartDropsAnUnreadOk() {
        storeWithStatus(ContainerStatusDto.OK);

        service.requestContainer(startRequest());

        assertTrue(containerStorage.getContainer(USER_ID, COURSE_ID, false).isEmpty());
    }

    @Test
    void aNewStartDropsAnUnreadKo() {
        storeWithStatus(ContainerStatusDto.KO);

        service.requestContainer(startRequest());

        assertTrue(containerStorage.getContainer(USER_ID, COURSE_ID, false).isEmpty());
    }

    @Test
    void aNewStartKeepsAStartStillInProgress() {
        storeWithStatus(ContainerStatusDto.PENDING);
        service.requestContainer(startRequest());
        assertEquals(ContainerStatusDto.PENDING, statusInStorage());

        storeWithStatus(ContainerStatusDto.CHECKING);
        service.requestContainer(startRequest());
        assertEquals(ContainerStatusDto.CHECKING, statusInStorage());
    }

    private void storeWithStatus(ContainerStatusDto status) {
        ContainerDto containerDto = new ContainerDto(
                "user-1",
                "password",
                new ArrayList<>(),
                LocalDateTime.now()
        );
        containerDto.setNeedsNewGpu(false);
        containerDto.setStatus(status);
        containerStorage.addContainer(containerDto, USER_ID, COURSE_ID);
    }

    private ContainerStatusDto statusInStorage() {
        return containerStorage.getContainer(USER_ID, COURSE_ID, false).orElseThrow().getStatus();
    }

    private static ContainerRequest startRequest() {
        return ContainerRequest.newBuilder()
                .setUserID(USER_ID)
                .setCourseID(COURSE_ID)
                .build();
    }
}
