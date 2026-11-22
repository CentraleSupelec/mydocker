package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.ContainerStatusRequest;
import fr.centralesupelec.gRPC.ContainerStatusResponse;
import fr.centralesupelec.thuv.dtos.ContainerDto;
import fr.centralesupelec.thuv.dtos.ContainerStatusDto;
import fr.centralesupelec.thuv.dtos.ContainerSwarmStateDto;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.storage.ContainerStorage;
import fr.centralesupelec.thuv.test_connection_scheduler.ContainerTestConnectionTaskScheduler;
import fr.centralesupelec.thuv.test_connection_scheduler.dtos.ContainerScheduledDto;
import io.grpc.stub.StreamObserver;
import lombok.RequiredArgsConstructor;
import org.apache.commons.lang3.StringUtils;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

@RequiredArgsConstructor
public class ContainerStatusResponseStreamObserver implements StreamObserver<ContainerStatusResponse> {
    public static final String NO_SUITABLE_NODE = "no suitable node";
    private final Logger logger = LoggerFactory.getLogger(ContainerStatusResponseStreamObserver.class);
    private final ContainerStorage containerStorage;
    // Not final to avoid circular dependency
    private ContainerStatusConfigureService containerStatusConfigureService;
    private final ContainerTestConnectionTaskScheduler containerTestConnectionTaskScheduler;
    private final Cluster cluster;

    public void onNext(ContainerStatusResponse containerStatusResponse) {
        // Never consume the record here: a read that removes it would take a final OK or KO away
        // from the student's page whenever a tick lands before the watch is switched off, and the
        // page would then wait on an empty answer with no end.
        ContainerDto containerDto = containerStorage.getContainer(
                containerStatusResponse.getUserID(), containerStatusResponse.getCourseID(), false
        ).orElse(null);
        logger.debug(
                "ContainerStatusResponse received for courseId {} / userId {} / admin {} ; containerDto is {}",
                containerStatusResponse.getCourseID(),
                containerStatusResponse.getUserID(),
                containerStatusResponse.getIsAdmin(),
                containerDto
        );
        if (containerDto == null) {
            return;
        }
        switch (containerStatusResponse.getState()) {
            case FAILED, REJECTED, ORPHANED, SHUTDOWN, COMPLETE -> {
                containerDto.setStatus(ContainerStatusDto.KO);
                containerStatusConfigureService.configureContainerStatus(
                        containerStatusResponse.getCourseID(),
                        containerStatusResponse.getUserID(),
                        ContainerStatusRequest.Action.off
                );
            }
            case RUNNING -> {
                // Only an environment still waiting for its first connection test gets one
                // scheduled, and only if it has none scheduled already. The status stream ticks
                // once a second per watched environment: sending an environment that is already
                // OK round again marked it CHECKING, ran the test, marked it OK, and wrote one
                // activity row, every second, for as long as it was watched.
                if (containerDto.getStatus() == ContainerStatusDto.PENDING
                        && !containerTestConnectionTaskScheduler.containerScheduledDtoExists(
                                ContainerUtilsService.generateKey(
                                        containerStatusResponse.getUserID(),
                                        containerStatusResponse.getCourseID()
                                )
                        )
                ) {
                    containerDto.setStatus(ContainerStatusDto.CHECKING);
                    containerTestConnectionTaskScheduler.addContainerScheduledDto(
                            new ContainerScheduledDto()
                                    .setContainerDto(containerDto)
                                    .setUserId(containerStatusResponse.getUserID())
                                    .setCourseId(containerStatusResponse.getCourseID())
                    );
                }
            }
            case PENDING -> {
                if (containerStatusResponse.getErrorMessage().contains(NO_SUITABLE_NODE)
                    && !containerTestConnectionTaskScheduler.containerScheduledDtoExists(
                        ContainerUtilsService.generateKey(
                            containerStatusResponse.getUserID(),
                            containerStatusResponse.getCourseID()
                        ))
                ) {
                    containerTestConnectionTaskScheduler.addContainerScheduledDto(
                            new ContainerScheduledDto()
                                    .setContainerDto(containerDto)
                                    .setUserId(containerStatusResponse.getUserID())
                                    .setCourseId(containerStatusResponse.getCourseID())
                    );
                }
            }
            default -> {
                containerDto.setStatus(ContainerStatusDto.PENDING);
            }
        }
        containerStorage.setContainerState(
                containerStatusResponse.getUserID(),
                containerStatusResponse.getCourseID(),
                ContainerSwarmStateDto.valueOf(containerStatusResponse.getState().name())
        );
        if (!StringUtils.isBlank(containerStatusResponse.getErrorMessage())) {
            containerDto.setCreationError(containerStatusResponse.getErrorMessage());
        }
    }

    public void onError(Throwable throwable) {
        logger.error("Error requesting a container status.\n Please restart the go API then this service.");
        if (logger.isDebugEnabled()) {
            throwable.printStackTrace();
        }
        containerStatusConfigureService.setShouldInitializeStub(cluster.getName(), true);
    }

    public void onCompleted() {
    }

    public void setContainerStatusConfigureService(ContainerStatusConfigureService containerStatusConfigureService) {
        this.containerStatusConfigureService = containerStatusConfigureService;
        this.containerTestConnectionTaskScheduler.setContainerStatusConfigureService(containerStatusConfigureService);
    }

}
