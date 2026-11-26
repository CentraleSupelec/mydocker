package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.containerServiceGrpc;
import fr.centralesupelec.thuv.model.Cluster;
import fr.centralesupelec.thuv.repository.ClusterRepository;
import io.grpc.ManagedChannel;
import io.grpc.StatusRuntimeException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Service;
import com.google.protobuf.Empty;

import java.time.Duration;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

@Service
public class ConnectedUsersByCourseIdMapService {
    private static final Logger logger = LoggerFactory.getLogger(ConnectedUsersByCourseIdMapService.class);
    private final Map<String, ManagedChannel> channels;
    private final ClusterRepository clusterRepository;
    private final Duration fanoutDeadline;

    public ConnectedUsersByCourseIdMapService(
            Map<String, ManagedChannel> channels,
            ClusterRepository clusterRepository,
            @Value("${go.app.fanout-deadline:5s}") Duration fanoutDeadline
    ) {
        this.channels = channels;
        this.clusterRepository = clusterRepository;
        this.fanoutDeadline = FanoutDeadline.requirePositive(fanoutDeadline);
    }

    /**
     * Connected users per course, summed over every cluster. A cluster that has no current channel,
     * fails, or does not answer within the deadline is skipped. Clusters are asked one after the
     * other, so each unreachable cluster adds up to one deadline.
     */
    public Map<String, Integer> getConnectedUsers() {
        Map<String, Integer>  connectedUsersByCourseIdMap = new HashMap<>();
        List<Cluster> clusters = clusterRepository.findAll();

        for (Cluster cluster : clusters) {
            try {
                // Without a deadline, a cluster whose port drops packets holds the admin course
                // list for the whole TCP connect timeout.
                containerServiceGrpc.containerServiceBlockingStub stub = containerServiceGrpc
                        .newBlockingStub(channels.get(cluster.getName()))
                        .withDeadlineAfter(fanoutDeadline.toMillis(), TimeUnit.MILLISECONDS);
                Map<String, Integer> connectedUsersByCourseIdMapForCurrentCluster = stub.getConnectedUsersByCourseIdMap(Empty.getDefaultInstance())
                    .getConnectedUsersByCourseIdMapMap();
                connectedUsersByCourseIdMapForCurrentCluster.forEach((courseId, count) ->
                    connectedUsersByCourseIdMap.merge(courseId, count, Integer::sum)
            );
                logger.info("Retrieved connected users by courseId for cluster '{}'", cluster.getName());
            } catch (StatusRuntimeException e) {
                logger.warn(
                        "Could not retrieve connected users by courseId for cluster '{}' ({})",
                        cluster.getName(), e.getStatus().getCode()
                );
            } catch (IllegalStateException e) {
                // Cluster created, edited or deleted since startup: no channel until the restart.
                logger.warn("Skipped cluster '{}' for connected users: {}", cluster.getName(), e.getMessage());
            }
        }

        return connectedUsersByCourseIdMap;
    }
}
