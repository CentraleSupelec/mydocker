package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.ContainerResponse;
import fr.centralesupelec.gRPC.ContainerStatusRequest;
import fr.centralesupelec.thuv.autoscaling.service.InitAutoscalingService;
import fr.centralesupelec.thuv.dtos.ContainerDto;
import fr.centralesupelec.thuv.dtos.ContainerStatusDto;
import fr.centralesupelec.thuv.mappers.GrpcResponsePortToContainerPortDtoMapper;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.storage.ContainerStorage;
import io.grpc.stub.StreamObserver;
import io.micrometer.common.util.StringUtils;
import io.sentry.Sentry;
import lombok.RequiredArgsConstructor;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.time.LocalDateTime;
import java.util.List;
import java.util.Optional;
import java.util.stream.Collectors;

@RequiredArgsConstructor
public class ContainerResponseStreamObserver implements StreamObserver<ContainerResponse> {
    private static final Logger logger = LoggerFactory.getLogger(ContainerResponseStreamObserver.class);
    // Same code and detail key as the Go API's generic start error, so the front shows it as one.
    static final String CONTAINER_START_ERROR = "container.start-failed";
    static final String CONTAINER_START_ERROR_DETAIL_KEY = "detail";
    static final String PUBLISHED_WITHOUT_INTERNET_DETAIL =
            "The lab came back with a published port although the course has no internet access";

    private final GrpcResponsePortToContainerPortDtoMapper grpcResponsePortToContainerPortDtoMapper;
    private final UserCourseRepository userCourseRepository;
    private final CourseRepository courseRepository;
    private final ContainerStatusConfigureService containerStatusConfigureService;
    private final ContainerStorage containerStorage;
    private RequestContainerService requestContainerService;
    private final Cluster cluster;
    private final InitAutoscalingService initAutoscalingService;
    private final ShutdownContainerService shutdownContainerService;

    @Override
    public void onNext(ContainerResponse containerResponse) {
        Optional<Course> course = findCourse(containerResponse);
        boolean publishedWithoutInternet = publishesPortWithoutInternet(containerResponse, course);
        ContainerDto containerDto;
        if (publishedWithoutInternet) {
            logger.error(
                    "Lab {}-{} of a course without internet came back with a published port; refusing and shutting it down",
                    containerResponse.getUserID(),
                    containerResponse.getCourseID()
            );
            containerDto = refusedContainer();
        } else {
            containerDto = mapContainerResponseToContainer(containerResponse, course);
            saveUserPasswordInDb(containerResponse);
        }
        logger.debug(
                "ContainerResponse received for courseId {} / userId {} ; containerDto is {}",
                containerResponse.getCourseID(),
                containerResponse.getUserID(),
                containerDto
        );
        String key = ContainerUtilsService.generateKey(containerResponse.getUserID(), containerResponse.getCourseID());
        containerStorage.lock(key);
        try {
            containerStorage.addContainer(
                containerDto,
                containerResponse.getUserID(),
                containerResponse.getCourseID()
            );
        } finally {
            containerStorage.unlock(key);
        }

        if (publishedWithoutInternet) {
            // onNext runs on the gRPC callback thread: an exception here would cancel the whole
            // getContainer stream of the cluster, so a failure is logged, not thrown.
            // A status watch left on by an earlier request could move the refused record back to
            // PENDING and then OK, so it is switched off first.
            try {
                containerStatusConfigureService.configureContainerStatus(
                        containerResponse.getCourseID(),
                        containerResponse.getUserID(),
                        ContainerStatusRequest.Action.off
                );
            } catch (RuntimeException e) {
                logger.error(
                        "Could not stop the status watch of refused lab {}-{}",
                        containerResponse.getUserID(),
                        containerResponse.getCourseID(),
                        e
                );
                Sentry.captureException(e);
            }
            try {
                shutdownContainerService.shutdownContainerWithoutRequest(
                        containerResponse.getUserID(), containerResponse.getCourseID()
                );
            } catch (RuntimeException e) {
                logger.error(
                        "Could not shut down lab {}-{} of a course without internet",
                        containerResponse.getUserID(),
                        containerResponse.getCourseID(),
                        e
                );
                Sentry.captureException(e);
            }
            return;
        }

        if (!containerDto.getStatus().equals(ContainerStatusDto.KO)) {
            containerStatusConfigureService.configureContainerStatus(
                containerResponse.getCourseID(),
                containerResponse.getUserID(),
                ContainerStatusRequest.Action.on
            );
        }
    }

    /**
     * The record a student polls for a refused lab: failed, with no address, port or credentials.
     * If the shutdown does not go through, the lab keeps running with internet until its deletion
     * time, so nothing that would let the student reach it may be stored.
     */
    static ContainerDto refusedContainer() {
        ContainerDto containerDto = new ContainerDto("", "", List.of(), LocalDateTime.now());
        containerDto.setStatus(ContainerStatusDto.KO);
        containerDto.setCreationError(CONTAINER_START_ERROR);
        containerDto.getErrorParams().put(CONTAINER_START_ERROR_DETAIL_KEY, PUBLISHED_WITHOUT_INTERNET_DETAIL);
        return containerDto;
    }

    /**
     * A lab of a course without internet publishes no port. A published port means the Go API
     * did not apply the flag (an older version ignores the field) or reused a lab started
     * before the flag was set: that lab has internet, so it is refused rather than served.
     */
    static boolean publishesPortWithoutInternet(ContainerResponse containerResponse, Optional<Course> course) {
        return course.isPresent()
                && course.get().isNoInternet()
                && StringUtils.isBlank(containerResponse.getError())
                && containerResponse.getPortsList().stream().anyMatch(port -> port.getMapTo() != 0);
    }

    private Optional<Course> findCourse(ContainerResponse containerResponse) {
        try {
            return courseRepository.findById(Long.parseLong(containerResponse.getCourseID()));
        } catch (NumberFormatException ignored) {
            return Optional.empty();
        }
    }

    @Override
    public void onError(Throwable throwable) {
        logger.error("Error requesting a container.\n Please restart the go API then this service.");
        if (logger.isDebugEnabled()) {
            throwable.printStackTrace();
        }
        Sentry.captureMessage("Unable to obtain the container");
        requestContainerService.setShouldInitializeStub(cluster.getName(), true);
        // We need to resend a request to initialize autoscaling
        initAutoscalingService.setIsAutoscalingInitialized(cluster.getName(), false);
    }

    @Override
    public void onCompleted() {
    }

    private ContainerDto mapContainerResponseToContainer(ContainerResponse containerResponse, Optional<Course> course) {
        ContainerDto containerDto = new ContainerDto(
            containerResponse.getUserPassword().getUsername(),
            containerResponse.getUserPassword().getPassword(),
            containerResponse.getPortsList()
                    .stream()
                    .map(grpcResponsePortToContainerPortDtoMapper::convertToContainerPortDto)
                    .collect(Collectors.toList()),
            LocalDateTime.now()
        );

        containerDto.setIp(containerResponse.getIpAddress());

        // Need to change it if different auth method
        containerDto.setCreationError(containerResponse.getError());
        if (StringUtils.isNotBlank(containerResponse.getError())) {
            containerDto.setStatus(ContainerStatusDto.KO);
        }
        containerDto.setCreationError(containerResponse.getError());
        containerDto.getErrorParams().putAll(containerResponse.getErrorParamsMap());
        containerDto.setDeletionTime(containerResponse.getDeletionTime());
        containerDto.setNeedsNewGpu(course.isPresent() && course.get().getComputeType().isGpu());
        return containerDto;
    }

    private void saveUserPasswordInDb(ContainerResponse containerResponse) {
        try {
            userCourseRepository.findByUserIdAndCourseId(
                    Long.parseLong(containerResponse.getUserID()),
                    Long.parseLong(containerResponse.getCourseID())
            ).ifPresent(
                    userCourse -> {
                        userCourse
                                .setUsername(
                                        containerResponse.getUserPassword().getUsername()
                                )
                                .setPassword(
                                        containerResponse.getUserPassword().getPassword()
                                );
                        userCourseRepository.saveAndFlush(userCourse);
                    }
            );
        } catch (NumberFormatException ignored) {
            return;
        }
    }

    public void setRequestContainerService(RequestContainerService requestContainerService) {
        this.requestContainerService = requestContainerService;
    }
}
