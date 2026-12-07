package fr.centralesupelec.thuv.scale_up;

import fr.centralesupelec.thuv.mappers.SessionWithCourseMapper;
import fr.centralesupelec.thuv.repository.CourseSessionRepository;
import fr.centralesupelec.thuv.scale_up.dtos.CleanDeploymentDto;
import fr.centralesupelec.thuv.scale_up.dtos.DeploymentDto;
import fr.centralesupelec.thuv.scale_up.dtos.LaunchDeploymentDto;
import fr.centralesupelec.thuv.scale_up.mappers.DeploymentMapper;
import fr.centralesupelec.thuv.scale_up.mappers.OVHRegionWorkerWithSessionMapper;
import fr.centralesupelec.thuv.scale_up.model.CleanDeployment;
import fr.centralesupelec.thuv.scale_up.model.Deployment;
import fr.centralesupelec.thuv.scale_up.model.LaunchDeployment;
import fr.centralesupelec.thuv.scale_up.repository.DeploymentRepository;
import fr.centralesupelec.thuv.scale_up.repository.OVHRegionWorkerRepository;
import fr.centralesupelec.thuv.scale_up.services.DeleteDeploymentService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.data.domain.PageImpl;
import org.springframework.data.domain.Pageable;
import org.springframework.data.web.PageableHandlerMethodArgumentResolver;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.setup.MockMvcBuilders;

import java.time.ZoneId;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

/**
 * GET /admin/deployment answers one page of deployments, never the whole history.
 * Plain Mockito and a standalone MockMvc: no Spring context, no database. The newest-first order
 * of the SQL itself is a recette claim on PostgreSQL.
 */
class DeploymentControllerPageTest {
    private static final long TOTAL = 60L;

    private final DeploymentRepository deploymentRepository = mock(DeploymentRepository.class);
    private final DeploymentMapper deploymentMapper = mock(DeploymentMapper.class);
    private MockMvc mockMvc;

    @BeforeEach
    void setUp() {
        DeploymentController controller = new DeploymentController(
                deploymentRepository,
                deploymentMapper,
                mock(SessionWithCourseMapper.class),
                mock(CourseSessionRepository.class),
                ZoneId.of("UTC"),
                mock(OVHRegionWorkerRepository.class),
                mock(OVHRegionWorkerWithSessionMapper.class),
                mock(DeleteDeploymentService.class)
        );
        mockMvc = MockMvcBuilders.standaloneSetup(controller)
                .setCustomArgumentResolvers(new PageableHandlerMethodArgumentResolver())
                .build();

        LaunchDeployment launch = new LaunchDeployment();
        launch.setId(2L);
        CleanDeployment clean = new CleanDeployment();
        clean.setId(1L);
        when(deploymentRepository.findByOrderByStartDateTimeDesc(any(Pageable.class)))
                .thenAnswer(invocation -> new PageImpl<Deployment>(
                        List.of(launch, clean), invocation.getArgument(0), TOTAL
                ));
        when(deploymentMapper.convertToDto(any(Deployment.class))).thenAnswer(invocation -> {
            Deployment deployment = invocation.getArgument(0);
            DeploymentDto dto = deployment instanceof LaunchDeployment
                    ? new LaunchDeploymentDto()
                    : new CleanDeploymentDto();
            dto.setId(deployment.getId());
            return dto;
        });
    }

    @Test
    void pageAndSizeReachTheRepository() throws Exception {
        mockMvc.perform(get("/admin/deployment").param("page", "2").param("size", "25"))
                .andExpect(status().isOk());

        Pageable pageable = pageableSentToTheRepository();
        assertThat(pageable.getPageNumber()).isEqualTo(2);
        assertThat(pageable.getPageSize()).isEqualTo(25);
    }

    @Test
    void withoutParametersTheFirstPageHolds25() throws Exception {
        mockMvc.perform(get("/admin/deployment"))
                .andExpect(status().isOk());

        Pageable pageable = pageableSentToTheRepository();
        assertThat(pageable.getPageNumber()).isEqualTo(0);
        assertThat(pageable.getPageSize()).isEqualTo(25);
    }

    @Test
    void answersASpringPageOfDeployments() throws Exception {
        mockMvc.perform(get("/admin/deployment").param("page", "1").param("size", "25"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.content.length()").value(2))
                .andExpect(jsonPath("$.content[0].id").value(2))
                .andExpect(jsonPath("$.content[1].id").value(1))
                .andExpect(jsonPath("$.totalElements").value(TOTAL))
                .andExpect(jsonPath("$.number").value(1))
                .andExpect(jsonPath("$.size").value(25));
    }

    @Test
    void eachDeploymentKeepsItsType() throws Exception {
        mockMvc.perform(get("/admin/deployment").param("page", "0").param("size", "25"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.content[0].type").value("launch"))
                .andExpect(jsonPath("$.content[1].type").value("clean"));
    }

    @Test
    void neverLoadsTheWholeHistory() throws Exception {
        mockMvc.perform(get("/admin/deployment").param("page", "0").param("size", "25"))
                .andExpect(status().isOk());

        verify(deploymentRepository, never()).findByOrderByStartDateTimeDesc();
        verify(deploymentRepository, never()).findAll();
    }

    private Pageable pageableSentToTheRepository() {
        ArgumentCaptor<Pageable> captor = ArgumentCaptor.forClass(Pageable.class);
        verify(deploymentRepository).findByOrderByStartDateTimeDesc(captor.capture());
        return captor.getValue();
    }
}
