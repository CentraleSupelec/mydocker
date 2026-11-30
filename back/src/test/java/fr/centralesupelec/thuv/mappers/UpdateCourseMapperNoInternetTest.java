package fr.centralesupelec.thuv.mappers;

import com.fasterxml.jackson.databind.ObjectMapper;
import fr.centralesupelec.thuv.dtos.AdminUpdateCourseDto;
import fr.centralesupelec.thuv.dtos.PortDto;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.ConnectionType;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.Port;
import fr.centralesupelec.thuv.repository.ComputeTypeRepository;
import fr.centralesupelec.thuv.repository.SlurmClusterRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.web.server.ResponseStatusException;

import java.time.ZoneId;
import java.util.List;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

class UpdateCourseMapperNoInternetTest {

    private final ComputeTypeRepository computeTypeRepository = mock(ComputeTypeRepository.class);
    private final PortsMapper portsMapper = mock(PortsMapper.class);

    private final UpdateCourseMapper mapper = new UpdateCourseMapper(
            portsMapper,
            mock(SessionMapper.class),
            new ObjectMapper(),
            computeTypeRepository,
            ZoneId.of("Europe/Paris"),
            mock(SlurmClusterRepository.class)
    );

    private static PortDto port(int mapPort, ConnectionType type, boolean required) {
        PortDto port = new PortDto();
        port.setMapPort(mapPort);
        port.setConnectionType(type.name());
        port.setRequiredToAccessContainer(required);
        return port;
    }

    @BeforeEach
    void stubCollaborators() {
        when(computeTypeRepository.findById(any())).thenReturn(Optional.of(new ComputeType()));
        when(portsMapper.convertDTOToModel(any())).thenAnswer(invocation -> {
            PortDto dto = invocation.getArgument(0);
            Port port = new Port();
            port.setMapPort(dto.getMapPort());
            port.setConnectionType(ConnectionType.valueOf(dto.getConnectionType()));
            port.setRequiredToAccessContainer(dto.getRequiredToAccessContainer());
            return port;
        });
    }

    private AdminUpdateCourseDto dto(Boolean noInternet, PortDto... ports) {
        AdminUpdateCourseDto dto = new AdminUpdateCourseDto();
        dto.setComputeTypeId(1L);
        dto.setSessions(List.of());
        dto.setPorts(List.of(ports));
        dto.setNoInternet(noInternet);
        return dto;
    }

    @Test
    void setsTheFlagFromTheDto() {
        Course course = new Course();
        mapper.updateChanges(course, dto(true, port(8888, ConnectionType.HTTP, true)));
        assertTrue(course.isNoInternet());

        mapper.updateChanges(course, dto(false, port(8888, ConnectionType.HTTP, true)));
        assertFalse(course.isNoInternet());
    }

    @Test
    void keepsTheStoredFlagWhenTheDtoLeavesItOut() {
        Course course = new Course();
        course.setNoInternet(true);
        mapper.updateChanges(course, dto(null, port(8888, ConnectionType.HTTP, true)));
        assertTrue(course.isNoInternet());
    }

    @Test
    void refusesARequiredNonHttpPortWithoutInternet() {
        ResponseStatusException thrown = assertThrows(
                ResponseStatusException.class,
                () -> mapper.updateChanges(new Course(), dto(
                        true,
                        port(8888, ConnectionType.HTTP, true),
                        port(22, ConnectionType.SSH, true)
                ))
        );
        assertTrue(thrown.getReason().contains("22 (SSH)"), thrown.getReason());
    }

    @Test
    void refusesWhenTheStoredFlagIsKeptAndARequiredNonHttpPortIsAdded() {
        Course course = new Course();
        course.setNoInternet(true);
        ResponseStatusException thrown = assertThrows(
                ResponseStatusException.class,
                () -> mapper.updateChanges(course, dto(
                        null,
                        port(8888, ConnectionType.HTTP, true),
                        port(22, ConnectionType.SSH, true)
                ))
        );
        assertTrue(thrown.getReason().contains("22 (SSH)"), thrown.getReason());
    }

    @Test
    void refusesACourseWithoutAnyHttpPort() {
        ResponseStatusException thrown = assertThrows(
                ResponseStatusException.class,
                () -> mapper.updateChanges(new Course(), dto(true, port(22, ConnectionType.SSH, false)))
        );
        assertTrue(thrown.getReason().contains("at least one HTTP port"), thrown.getReason());
        assertThrows(ResponseStatusException.class, () -> mapper.updateChanges(new Course(), dto(true)));
    }

    @Test
    void refusesAPortPlaceholderInTheCommand() {
        AdminUpdateCourseDto dto = dto(true, port(8888, ConnectionType.HTTP, true));
        dto.setCommand("jupyter lab --port={{PORT['8888']}}");
        ResponseStatusException thrown = assertThrows(
                ResponseStatusException.class,
                () -> mapper.updateChanges(new Course(), dto)
        );
        assertTrue(thrown.getReason().contains("port placeholder"), thrown.getReason());
    }

    @Test
    void acceptsAPortPlaceholderWithInternet() {
        AdminUpdateCourseDto dto = dto(false, port(8888, ConnectionType.HTTP, true));
        dto.setCommand("jupyter lab --port={{PORT['8888']}}");
        assertDoesNotThrow(() -> mapper.updateChanges(new Course(), dto));
    }

    @Test
    void acceptsAnOptionalNonHttpPortWithoutInternet() {
        assertDoesNotThrow(() -> mapper.updateChanges(new Course(), dto(
                true,
                port(8888, ConnectionType.HTTP, true),
                port(22, ConnectionType.SSH, false)
        )));
    }

    @Test
    void acceptsARequiredNonHttpPortWithInternet() {
        assertDoesNotThrow(() -> mapper.updateChanges(new Course(), dto(
                false,
                port(22, ConnectionType.SSH, true)
        )));
    }
}
