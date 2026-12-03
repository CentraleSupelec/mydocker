package fr.centralesupelec.thuv.autoscaling.service;

import fr.centralesupelec.thuv.mappers.ComputeTypeMapper;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import fr.centralesupelec.thuv.repository.ComputeTypeRepository;
import ch.qos.logback.classic.Logger;
import ch.qos.logback.classic.spi.ILoggingEvent;
import ch.qos.logback.core.read.ListAppender;
import org.junit.jupiter.api.Test;
import org.slf4j.LoggerFactory;

import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.mockito.Mockito.doNothing;
import static org.mockito.Mockito.doThrow;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.spy;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

class InitAutoscalingServiceTest {

    private final ClusterRepository clusterRepository = mock(ClusterRepository.class);
    private final InitAutoscalingService service = spy(new InitAutoscalingService(
            Map.of(),
            mock(ComputeTypeRepository.class),
            mock(ComputeTypeMapper.class),
            clusterRepository
    ));

    // A failed init is logged and swallowed: the caller (a deployment) must not fail because of it.
    @Test
    void aFailedInitIsLoggedAndDoesNotThrow() throws Exception {
        Cluster cluster = new Cluster().setName("c1").setDeploymentEnabled(true);
        when(clusterRepository.findAll()).thenReturn(List.of(cluster));
        service.init();
        doThrow(new Exception("go api down")).when(service).sendInitRequest(cluster);

        assertThatCode(() -> service.initAutoscalingByCluster(cluster)).doesNotThrowAnyException();

        // Not marked as initialized, so the next deployment tries again.
        service.initAutoscalingByCluster(cluster);
        verify(service, times(2)).sendInitRequest(cluster);
    }

    @Test
    void theLoggedFailureNamesTheClusterAndTheError() throws Exception {
        Cluster cluster = new Cluster().setName("c1").setDeploymentEnabled(true);
        when(clusterRepository.findAll()).thenReturn(List.of(cluster));
        service.init();
        doThrow(new Exception("go api down")).when(service).sendInitRequest(cluster);

        Logger serviceLogger = (Logger) LoggerFactory.getLogger(InitAutoscalingService.class);
        ListAppender<ILoggingEvent> appender = new ListAppender<>();
        appender.start();
        serviceLogger.addAppender(appender);
        try {
            service.initAutoscalingByCluster(cluster);
        } finally {
            serviceLogger.detachAppender(appender);
        }

        assertThat(appender.list)
                .extracting(ILoggingEvent::getFormattedMessage)
                .contains("Could not initialize autoscaling config for cluster c1 : go api down");
    }

    // A cluster created or renamed after boot is not in the map: it must not throw.
    @Test
    void aClusterUnknownAtBootIsTreatedAsNotInitialisedAndDoesNotThrow() throws Exception {
        Cluster cluster = new Cluster().setName("created-after-boot").setDeploymentEnabled(true);
        doNothing().when(service).sendInitRequest(cluster);

        assertThatCode(() -> service.initAutoscalingByCluster(cluster)).doesNotThrowAnyException();

        verify(service).sendInitRequest(cluster);
    }
}
