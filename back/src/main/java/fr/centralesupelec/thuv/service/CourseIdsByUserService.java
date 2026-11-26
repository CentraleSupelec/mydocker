package fr.centralesupelec.thuv.service;

import fr.centralesupelec.gRPC.CourseIds;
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
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

@Service
public class CourseIdsByUserService {
    private static final Logger logger = LoggerFactory.getLogger(CourseIdsByUserService.class);
    private final Map<String, ManagedChannel> channels;
    private final ClusterRepository clusterRepository;
    private final Duration fanoutDeadline;

    public CourseIdsByUserService(
            Map<String, ManagedChannel> channels,
            ClusterRepository clusterRepository,
            @Value("${go.app.fanout-deadline:5s}") Duration fanoutDeadline
    ) {
        this.channels = channels;
        this.clusterRepository = clusterRepository;
        this.fanoutDeadline = FanoutDeadline.requirePositive(fanoutDeadline);
    }

    /**
     * Active course ids per user, merged over every cluster. A cluster that has no current channel,
     * fails, or does not answer within the deadline is skipped. Clusters are asked one after the
     * other, so each unreachable cluster adds up to one deadline.
     */
    public Map<String, List<String>> getCourseIdsByUser() {
        List<Cluster> clusters = clusterRepository.findAll();
        Map<String, List<String>> result = new HashMap<>();

        for (Cluster cluster : clusters) {
            try {
                containerServiceGrpc.containerServiceBlockingStub stub =
                    containerServiceGrpc.newBlockingStub(channels.get(cluster.getName()))
                        .withDeadlineAfter(fanoutDeadline.toMillis(), TimeUnit.MILLISECONDS);

                Map<String, CourseIds> courseIdsByUserIdMap =
                    stub.getCourseIdsByUser(Empty.getDefaultInstance())
                        .getCourseIdsByUserIdMapMap();

                for (Map.Entry<String, CourseIds> entry : courseIdsByUserIdMap.entrySet()) {
                    result
                        .computeIfAbsent(entry.getKey(), k -> new ArrayList<>())
                        .addAll(entry.getValue().getCourseIdsList());
                }
                logger.info("Retrieved active courses by userId for cluster '{}'", cluster.getName());
            } catch (StatusRuntimeException e) {
                logger.warn(
                        "Could not get active courses by userId for cluster '{}' ({}: {})",
                        cluster.getName(), e.getStatus().getCode(), e.getStatus().getDescription()
                );
            } catch (IllegalStateException e) {
                // Cluster created, edited or deleted since startup: no channel until the restart.
                logger.warn("Skipped cluster '{}' for active courses: {}", cluster.getName(), e.getMessage());
            }
        }

        return result;
    }
}
