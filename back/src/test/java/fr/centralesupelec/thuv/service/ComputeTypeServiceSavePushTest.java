package fr.centralesupelec.thuv.service;

import fr.centralesupelec.thuv.autoscaling.service.InitAutoscalingService;
import fr.centralesupelec.thuv.dtos.ComputeTypeUpdateDto;
import fr.centralesupelec.thuv.mappers.ComputeTypeMapper;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.ComputeTypeRepository;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.scale_up.repository.OVHRegionWorkerRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.test.util.ReflectionTestUtils;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.clearInvocations;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

/**
 * An administrator who creates or saves a compute type causes a push to the Go API of its
 * cluster. That push names the type, so that the Go API can start creating VMs again for it if it
 * had stopped after failed Swarm joins. A save that changes nothing names it too. The push of a
 * delete names no type.
 */
class ComputeTypeServiceSavePushTest {
    private final ComputeTypeRepository computeTypeRepository = mock(ComputeTypeRepository.class);
    private final InitAutoscalingService initAutoscalingService = mock(InitAutoscalingService.class);
    private final ComputeTypeService service = new ComputeTypeService(
            computeTypeRepository,
            mock(ClusterRepository.class),
            mock(CourseRepository.class),
            mock(OVHRegionWorkerRepository.class),
            mock(ComputeTypeMapper.class),
            initAutoscalingService
    );

    private final Cluster cluster = new Cluster().setName("a").setDeploymentEnabled(true);
    private final ComputeTypeUpdateDto dto = mock(ComputeTypeUpdateDto.class);

    @BeforeEach
    void deploymentIsOn() {
        ReflectionTestUtils.setField(service, "deploymentEnabled", true);
        when(computeTypeRepository.countByTechnicalNameAndCluster("", cluster)).thenReturn(1L);
    }

    @Test
    void aSavedOrCreatedTypeIsPushedNamedWithItsTechnicalName() throws Exception {
        ComputeType existing = new ComputeType().setId(7L).setTechnicalName("gpu-a").setCluster(cluster);

        service.updateComputeType(dto, existing);

        verify(initAutoscalingService).sendInitRequest(cluster, "gpu-a");

        // A type being created is saved by the same call.
        ComputeType created = new ComputeType().setTechnicalName("cpu").setCluster(cluster);

        service.updateComputeType(dto, created);

        verify(initAutoscalingService).sendInitRequest(cluster, "cpu");
    }

    // Guard, green today: the save still answers when the Go API cannot be reached, and nothing
    // is pushed while deployment is off.
    @Test
    void aGoApiThatCannotBeReachedDoesNotFailTheSaveAndNothingIsSentWithDeploymentOff() throws Exception {
        ComputeType existing = new ComputeType().setId(7L).setTechnicalName("gpu-a").setCluster(cluster);
        doThrow(new Exception("go api down")).when(initAutoscalingService).sendInitRequest(eq(cluster), anyString());
        doThrow(new Exception("go api down")).when(initAutoscalingService).sendInitRequest(cluster);

        assertThatCode(() -> service.updateComputeType(dto, existing)).doesNotThrowAnyException();

        ReflectionTestUtils.setField(service, "deploymentEnabled", false);
        clearInvocations(initAutoscalingService);
        assertThat(service.updateComputeType(dto, existing)).isSameAs(existing);
        verify(initAutoscalingService, never()).sendInitRequest(eq(cluster), anyString());
        verify(initAutoscalingService, never()).sendInitRequest(cluster);
    }

    // Guard, green today: the push that follows a delete names no type.
    @Test
    void theDeleteOfATypeIsPushedWithNoName() throws Exception {
        ComputeType existing = new ComputeType().setId(7L).setTechnicalName("gpu-a").setCluster(cluster);

        service.deleteComputeType(existing);

        verify(initAutoscalingService, never()).sendInitRequest(eq(cluster), anyString());
    }
}
