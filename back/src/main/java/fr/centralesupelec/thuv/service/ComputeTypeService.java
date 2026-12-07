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
import lombok.RequiredArgsConstructor;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.dao.DataIntegrityViolationException;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.transaction.support.TransactionSynchronization;
import org.springframework.transaction.support.TransactionSynchronizationManager;
import org.springframework.web.server.ResponseStatusException;

import java.util.Optional;

@Service
@RequiredArgsConstructor
public class ComputeTypeService {
    private static final Logger logger = LoggerFactory.getLogger(ComputeTypeService.class);
    private final ComputeTypeRepository computeTypeRepository;
    private final ClusterRepository clusterRepository;
    private final CourseRepository courseRepository;
    private final OVHRegionWorkerRepository ovhRegionWorkerRepository;
    private final ComputeTypeMapper computeTypeMapper;
    private final InitAutoscalingService initAutoscalingService;

    @Value("${deployment_enabled}")
    private boolean deploymentEnabled;

    // Transactional so that a failure after the save (a flush error, for instance) rolls the row back.
    @Transactional
    public ComputeType updateComputeType(ComputeTypeUpdateDto dto, ComputeType computeType) {
        // Checked on the request before the mapper changes the entity: a query run after that change
        // flushes the changed row first, and the unique key (technical name, cluster) then answers 500.
        this.validateAtMostOneEmptyTechnicalName(dto, computeType);
        computeTypeMapper.updateComputeType(dto, computeType);
        this.computeTypeRepository.saveAndFlush(computeType);
        pushToGoApiAfterCommit(computeType, computeType.getTechnicalName(), "Successfully updated autoscaling config");
        return computeType;
    }

    /**
     * The push is a blocking gRPC call: it runs after the commit so a slow Go API never holds a
     * row lock, and a rolled back change is never sent. The request may still hold its database
     * connection during the push. A failed push is logged only. Without an active transaction
     * synchronization it runs at once.
     * A save names the saved type, even if nothing changed, so the Go API resumes it if it had
     * stopped; a delete passes null and names no type.
     */
    private void pushToGoApiAfterCommit(ComputeType computeType, String savedTechnicalName, String successMessage) {
        if (!deploymentEnabled || computeType.getCluster() == null
                || !computeType.getCluster().getDeploymentEnabled()) {
            return;
        }
        Runnable push = () -> {
            try {
                if (savedTechnicalName == null) {
                    initAutoscalingService.sendInitRequest(computeType.getCluster());
                } else {
                    initAutoscalingService.sendInitRequest(computeType.getCluster(), savedTechnicalName);
                }
                logger.info(successMessage);
            } catch (Exception e) {
                logger.error(String.format("Could not update autoscaling config : %s", e.getMessage()), e);
            }
        };
        if (TransactionSynchronizationManager.isSynchronizationActive()) {
            TransactionSynchronizationManager.registerSynchronization(new TransactionSynchronization() {
                @Override
                public void afterCommit() {
                    push.run();
                }
            });
        } else {
            push.run();
        }
    }

    /**
     * A cluster has at most one compute type without an identifier (empty technical name); types
     * without a cluster form one group of their own. Reads the technical name and cluster the
     * request will give the type (no cluster in the request keeps the current one, as the mapper
     * does) and counts the other rows only, so a refused type is never stored. An unknown cluster
     * id is left to the mapper, which refuses it.
     */
    private void validateAtMostOneEmptyTechnicalName(ComputeTypeUpdateDto dto, ComputeType computeType) {
        if (!"".equals(dto.getTechnicalName())) {
            return;
        }
        Cluster cluster = computeType.getCluster();
        if (dto.getCluster() != null) {
            Optional<Cluster> requested = clusterRepository.findById(dto.getCluster());
            if (requested.isEmpty()) {
                return;
            }
            cluster = requested.get();
        }
        long others = computeType.getId() == null
                ? computeTypeRepository.countByTechnicalNameAndCluster("", cluster)
                : computeTypeRepository.countByTechnicalNameAndClusterAndIdNot("", cluster, computeType.getId());
        if (others > 0) {
            throw new ResponseStatusException(
                    HttpStatus.BAD_REQUEST,
                    "A cluster can have at most one compute type without an identifier (empty technical name)"
            );
        }
    }

    @Transactional
    public void deleteComputeType(ComputeType computeType) {
        long courses = courseRepository.countByComputeType(computeType);
        if (courses > 0) {
            throw new ResponseStatusException(
                    HttpStatus.CONFLICT,
                    String.format("Compute type is used by %d course(s); move them to another compute type first", courses)
            );
        }
        long workers = ovhRegionWorkerRepository.countByComputeType(computeType);
        if (workers > 0) {
            throw new ResponseStatusException(
                    HttpStatus.CONFLICT,
                    String.format("Compute type is used by %d deployment worker(s)", workers)
            );
        }
        try {
            this.computeTypeRepository.delete(computeType);
            this.computeTypeRepository.flush();
        } catch (DataIntegrityViolationException e) {
            // A course or worker took this compute type after the counts above.
            throw new ResponseStatusException(HttpStatus.CONFLICT, "Compute type is still in use", e);
        }
        // The Go API must drop the deleted type, so send it the complete list again.
        pushToGoApiAfterCommit(computeType, null, "Successfully updated autoscaling config after a compute type delete");
    }
}
