package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.ContainerResponse;
import fr.centralesupelec.gRPC.ContainerStatusRequest;
import fr.centralesupelec.gRPC.ResponsePort;
import fr.centralesupelec.gRPC.UserPasswordMethod;
import fr.centralesupelec.thuv.activity_logging.model.ActivityLogRecord;
import fr.centralesupelec.thuv.activity_logging.model.LogAction;
import fr.centralesupelec.thuv.activity_logging.repository.LogRecordRepository;
import fr.centralesupelec.thuv.activity_logging.services.ActivityLogger;
import fr.centralesupelec.thuv.autoscaling.service.InitAutoscalingService;
import fr.centralesupelec.thuv.dtos.ContainerDto;
import fr.centralesupelec.thuv.dtos.ContainerStatusDto;
import fr.centralesupelec.thuv.mappers.GrpcResponsePortToContainerPortDtoMapper;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.storage.ContainerStorage;
import fr.centralesupelec.thuv.storage.ShutdownStatusStorage;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.security.core.context.SecurityContextHolder;

import java.util.Map;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class ContainerResponseStreamObserverNoInternetTest {

    private final CourseRepository courseRepository = mock(CourseRepository.class);
    private final ContainerStatusConfigureService containerStatusConfigureService = mock(ContainerStatusConfigureService.class);
    private final ContainerStorage containerStorage = mock(ContainerStorage.class);
    private final ShutdownContainerService shutdownContainerService = mock(ShutdownContainerService.class);
    private final UserCourseRepository userCourseRepository = mock(UserCourseRepository.class);

    private final ContainerResponseStreamObserver observer = new ContainerResponseStreamObserver(
            new GrpcResponsePortToContainerPortDtoMapper(),
            userCourseRepository,
            courseRepository,
            containerStatusConfigureService,
            containerStorage,
            new Cluster(),
            mock(InitAutoscalingService.class),
            shutdownContainerService
    );

    @BeforeEach
    void noSecurityContext() {
        // onNext runs on the gRPC callback thread, where no HTTP request sets one.
        SecurityContextHolder.clearContext();
        when(userCourseRepository.findByUserIdAndCourseId(anyLong(), anyLong())).thenReturn(Optional.empty());
    }

    private static Optional<Course> course(boolean noInternet) {
        Course course = new Course();
        course.setNoInternet(noInternet);
        course.setComputeType(new ComputeType());
        return Optional.of(course);
    }

    private static ContainerResponse response(int mapTo, String error) {
        return ContainerResponse.newBuilder()
                .setUserID("7")
                .setCourseID("25")
                .setError(error)
                .setIpAddress("10.0.0.5")
                .setUserPassword(UserPasswordMethod.newBuilder().setUsername("lab-user").setPassword("lab-secret"))
                .addPorts(ResponsePort.newBuilder()
                        .setPortToMap(8888)
                        .setMapTo(mapTo)
                        .setConnexionType("HTTP")
                        .setHostname("lab.example"))
                .build();
    }

    @Test
    void refusesAPublishedPortOnACourseWithoutInternet() {
        assertTrue(ContainerResponseStreamObserver.publishesPortWithoutInternet(response(10101, ""), course(true)));
    }

    @Test
    void acceptsAnUnpublishedLabOnACourseWithoutInternet() {
        assertFalse(ContainerResponseStreamObserver.publishesPortWithoutInternet(response(0, ""), course(true)));
    }

    @Test
    void leavesCoursesWithInternetAlone() {
        assertFalse(ContainerResponseStreamObserver.publishesPortWithoutInternet(response(10101, ""), course(false)));
        assertFalse(ContainerResponseStreamObserver.publishesPortWithoutInternet(response(10101, ""), Optional.empty()));
    }

    @Test
    void leavesAnAlreadyFailedStartAlone() {
        assertFalse(ContainerResponseStreamObserver.publishesPortWithoutInternet(
                response(10101, "container.start-failed"), course(true)
        ));
    }

    @Test
    void onNextStoresKoAndShutsTheLabDown() {
        when(courseRepository.findById(25L)).thenReturn(course(true));

        assertDoesNotThrow(() -> observer.onNext(response(10101, "")));

        ArgumentCaptor<ContainerDto> stored = ArgumentCaptor.forClass(ContainerDto.class);
        verify(containerStorage).addContainer(stored.capture(), eq("7"), eq("25"));
        assertEquals(ContainerStatusDto.KO, stored.getValue().getStatus());
        assertEquals(ContainerResponseStreamObserver.CONTAINER_START_ERROR, stored.getValue().getCreationError());
        // Nothing the student could use to reach the lab if the shutdown does not go through.
        assertTrue(stored.getValue().getPorts().isEmpty());
        assertEquals("", stored.getValue().getUsername());
        assertEquals("", stored.getValue().getPassword());
        assertNull(stored.getValue().getIp());
        verify(userCourseRepository, never()).findByUserIdAndCourseId(anyLong(), anyLong());
        verify(shutdownContainerService).shutdownContainerWithoutRequest("7", "25");
        verify(containerStatusConfigureService).configureContainerStatus("25", "7", ContainerStatusRequest.Action.off);
        verify(containerStatusConfigureService, never())
                .configureContainerStatus(anyString(), anyString(), eq(ContainerStatusRequest.Action.on));
    }

    @Test
    void onNextStillShutsDownWhenStoppingTheStatusWatchFails() {
        when(courseRepository.findById(25L)).thenReturn(course(true));
        doThrow(new IllegalStateException("status stream down"))
                .when(containerStatusConfigureService)
                .configureContainerStatus("25", "7", ContainerStatusRequest.Action.off);

        assertDoesNotThrow(() -> observer.onNext(response(10101, "")));

        verify(shutdownContainerService).shutdownContainerWithoutRequest("7", "25");
    }

    @Test
    void onNextDoesNotThrowWhenTheShutdownFails() {
        when(courseRepository.findById(25L)).thenReturn(course(true));
        doThrow(new IllegalStateException("go api down"))
                .when(shutdownContainerService).shutdownContainerWithoutRequest("7", "25");

        assertDoesNotThrow(() -> observer.onNext(response(10101, "")));
    }

    @Test
    void onNextLeavesANormalLabAlone() {
        when(courseRepository.findById(25L)).thenReturn(course(false));

        observer.onNext(response(10101, ""));

        verify(shutdownContainerService, never()).shutdownContainerWithoutRequest(anyString(), anyString());
        verify(containerStatusConfigureService).configureContainerStatus("25", "7", ContainerStatusRequest.Action.on);
        ArgumentCaptor<ContainerDto> stored = ArgumentCaptor.forClass(ContainerDto.class);
        verify(containerStorage).addContainer(stored.capture(), eq("7"), eq("25"));
        assertEquals("lab.example", stored.getValue().getPorts().get(0).getHostname());
        assertEquals("lab-secret", stored.getValue().getPassword());
    }

    // A real ActivityLogger, so the request-path overload that reads the security context would
    // throw here: this is the crash the gRPC thread used to hit.
    @Test
    void shutdownWithoutRequestLogsUnderTheLabUserWithoutSecurityContext() {
        LogRecordRepository logRecordRepository = mock(LogRecordRepository.class);
        UserRepository userRepository = mock(UserRepository.class);
        User user = new User();
        user.setId(7L);
        user.setUsername("student");
        when(userRepository.getReferenceById(7L)).thenReturn(user);
        CourseRepository repository = mock(CourseRepository.class);
        when(repository.findById(25L)).thenReturn(Optional.empty());
        ShutdownStatusStorage shutdownStatusStorage = new ShutdownStatusStorage();
        ShutdownContainerService service = new ShutdownContainerService(
                Map.of(),
                shutdownStatusStorage,
                new ActivityLogger(logRecordRepository, userRepository),
                repository,
                mock(ClusterRepository.class)
        );

        assertDoesNotThrow(() -> service.shutdownContainerWithoutRequest("7", "25"));

        ArgumentCaptor<ActivityLogRecord> record = ArgumentCaptor.forClass(ActivityLogRecord.class);
        verify(logRecordRepository).save(record.capture());
        assertEquals(LogAction.ENVIRONMENT_SHUTDOWN, record.getValue().getAction());
        assertEquals("student", record.getValue().getUserEmail());
        assertEquals("25", record.getValue().getModelId());
        assertTrue(shutdownStatusStorage.getContainer("7", "25").isPresent());
    }
}
