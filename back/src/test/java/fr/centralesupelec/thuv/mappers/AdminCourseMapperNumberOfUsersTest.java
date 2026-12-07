package fr.centralesupelec.thuv.mappers;

import com.fasterxml.jackson.databind.ObjectMapper;
import fr.centralesupelec.thuv.dtos.AdminCourseDto;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.User;
import org.junit.jupiter.api.Test;

import java.time.LocalDateTime;
import java.time.ZoneId;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.mockito.Mockito.mock;

/**
 * The course list shows the number of enrolments, counted when the list is read. The counter stored
 * on the course row only ever went up, so it is never the source of the number any more.
 */
class AdminCourseMapperNumberOfUsersTest {
    private static final long STALE_STORED_COUNTER = 99L;

    private final AdminCourseMapper mapper = new AdminCourseMapper(
            mock(PortsMapper.class),
            ZoneId.of("Europe/Paris"),
            mock(SessionMapper.class),
            new ObjectMapper()
    );

    private static Course courseWithStoredCounter(long storedCounter) {
        User creator = new User();
        creator.setName("Ada");
        creator.setLastname("Lovelace");
        ComputeType computeType = new ComputeType();
        computeType.setId(1L);
        Course course = new Course();
        course.setId(5L);
        course.setCreator(creator);
        course.setComputeType(computeType);
        course.setCreatedOn(LocalDateTime.of(2026, 1, 1, 8, 0));
        course.setUpdatedOn(LocalDateTime.of(2026, 1, 2, 8, 0));
        course.setNumberOfUsers(storedCounter);
        return course;
    }

    @Test
    void listOverloadCarriesTheEnrolmentCountNotTheStoredCounter() {
        AdminCourseDto dto = mapper.convertToDto(courseWithStoredCounter(STALE_STORED_COUNTER), 1, 2, 3L);

        assertEquals(3L, dto.getNumberOfUsers());
        assertEquals(1, dto.getNumberOfConnectedUsers());
        assertEquals(2, dto.getNumberOfRecentUsers());
    }

    @Test
    void courseWithNoEnrolmentShowsZeroWhateverIsStored() {
        AdminCourseDto dto = mapper.convertToDto(courseWithStoredCounter(STALE_STORED_COUNTER), 0, 0, 0L);

        assertEquals(0L, dto.getNumberOfUsers());
    }

    @Test
    void singleCourseResponseDoesNotExposeTheStoredCounter() {
        AdminCourseDto dto = mapper.convertToDto(courseWithStoredCounter(STALE_STORED_COUNTER));

        assertNull(dto.getNumberOfUsers());
    }
}
