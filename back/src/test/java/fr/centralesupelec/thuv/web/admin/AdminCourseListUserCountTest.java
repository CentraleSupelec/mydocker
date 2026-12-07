package fr.centralesupelec.thuv.web.admin;

import com.fasterxml.jackson.databind.ObjectMapper;
import fr.centralesupelec.thuv.dtos.AdminCourseDto;
import fr.centralesupelec.thuv.mappers.AdminCourseMapper;
import fr.centralesupelec.thuv.mappers.PortsMapper;
import fr.centralesupelec.thuv.mappers.SessionMapper;
import fr.centralesupelec.thuv.mappers.UpdateCourseMapper;
import fr.centralesupelec.thuv.model.ComputeType;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.CourseStatus;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.security.MyUserDetails;
import fr.centralesupelec.thuv.service.ConnectedUsersByCourseIdMapService;
import fr.centralesupelec.thuv.service.CourseListService;
import fr.centralesupelec.thuv.service.CourseUpdateService;
import org.junit.jupiter.api.Test;
import org.springframework.data.domain.Page;
import org.springframework.data.domain.PageImpl;
import org.springframework.data.domain.PageRequest;
import org.springframework.data.domain.Pageable;
import org.springframework.data.domain.Sort;

import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.spy;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoMoreInteractions;
import static org.mockito.Mockito.when;

/**
 * GET admin/courses/ shows, per course, the number of enrolments. The numbers come from one grouped
 * query over all enrolments, read once per request: not a counter stored on the course, and not one
 * count per course of the page. Sorting by that column sorts on the same numbers.
 */
class AdminCourseListUserCountTest {
    private static final ZoneId ZONE = ZoneId.of("Europe/Paris");
    private static final long STALE_STORED_COUNTER = 40L;

    private final UserRepository userRepository = mock(UserRepository.class);
    private final CourseRepository courseRepository = mock(CourseRepository.class);
    private final UserCourseRepository userCourseRepository = mock(UserCourseRepository.class);
    private final AdminCourseMapper adminCourseMapper = new AdminCourseMapper(
            mock(PortsMapper.class), ZONE, mock(SessionMapper.class), new ObjectMapper()
    );
    private final CourseListService courseListService = mock(CourseListService.class);
    private final ConnectedUsersByCourseIdMapService connectedUsersService = mock(ConnectedUsersByCourseIdMapService.class);
    private final CourseController controller = new CourseController(
            userRepository,
            courseRepository,
            userCourseRepository,
            adminCourseMapper,
            mock(UpdateCourseMapper.class),
            courseListService,
            mock(CourseUpdateService.class),
            connectedUsersService,
            ZONE
    );

    private static Course course(long id, long storedCounter) {
        User creator = new User();
        creator.setName("Ada");
        creator.setLastname("Lovelace");
        ComputeType computeType = new ComputeType();
        computeType.setId(1L);
        Course course = new Course();
        course.setId(id);
        course.setCreator(creator);
        course.setComputeType(computeType);
        course.setCreatedOn(LocalDateTime.of(2026, 1, 1, 8, 0));
        course.setUpdatedOn(LocalDateTime.of(2026, 1, 2, 8, 0));
        course.setNumberOfUsers(storedCounter);
        return spy(course);
    }

    private static MyUserDetails admin() {
        Role role = mock(Role.class);
        when(role.getName()).thenReturn("ROLE_ADMIN");
        return new MyUserDetails(List.of(role), "admin@example.org", 1L, true);
    }

    private static List<Object[]> rows(long... idAndCountPairs) {
        java.util.ArrayList<Object[]> rows = new java.util.ArrayList<>();
        for (int i = 0; i < idAndCountPairs.length; i += 2) {
            rows.add(new Object[] {idAndCountPairs[i], idAndCountPairs[i + 1]});
        }
        return rows;
    }

    private void listReturns(List<Course> courses) {
        when(courseListService.getViewableCourse(any(), anyBoolean(), any(), any(), any()))
                .thenReturn(new PageImpl<>(courses));
        when(connectedUsersService.getConnectedUsers()).thenReturn(Map.of());
    }

    private Page<AdminCourseDto> list(Pageable pageable) {
        return controller.getCourses(admin(), "", List.of(CourseStatus.READY), null, pageable);
    }

    private static List<Long> ids(Page<AdminCourseDto> page) {
        return page.getContent().stream().map(AdminCourseDto::getId).toList();
    }

    @Test
    void listShowsTheEnrolmentCountOfEachCourse() {
        listReturns(List.of(
                course(1L, STALE_STORED_COUNTER), course(2L, STALE_STORED_COUNTER), course(3L, STALE_STORED_COUNTER)
        ));
        when(userCourseRepository.countUsersByCourse()).thenReturn(rows(1L, 5L, 3L, 2L));

        Page<AdminCourseDto> page = list(PageRequest.of(0, 25, Sort.by(Sort.Direction.DESC, "createdOn")));

        assertEquals(List.of(1L, 2L, 3L), ids(page));
        assertEquals(
                List.of(5L, 0L, 2L),
                page.getContent().stream().map(AdminCourseDto::getNumberOfUsers).toList(),
                "a course with no enrolment row counts 0"
        );
    }

    @Test
    void listCountsInOneGroupedQueryNotPerCourse() {
        Course first = course(1L, STALE_STORED_COUNTER);
        Course second = course(2L, STALE_STORED_COUNTER);
        Course third = course(3L, STALE_STORED_COUNTER);
        listReturns(List.of(first, second, third));
        when(userCourseRepository.countUsersByCourse()).thenReturn(rows(1L, 5L, 2L, 1L, 3L, 2L));

        list(PageRequest.of(0, 25, Sort.by(Sort.Direction.DESC, "createdOn")));

        verify(userCourseRepository, times(1)).countUsersByCourse();
        verify(userCourseRepository, times(1)).countRecentUsersByCourse(any());
        verifyNoMoreInteractions(userCourseRepository);
        for (Course course : List.of(first, second, third)) {
            verify(course, never()).getNumberOfUsers();
            verify(course, never()).getUserCourses();
        }
    }

    @Test
    void sortingByNumberOfUsersSortsOnTheEnrolmentCount() {
        listReturns(List.of(course(1L, 100L), course(2L, 1L), course(3L, 50L)));
        when(userCourseRepository.countUsersByCourse()).thenReturn(rows(1L, 1L, 2L, 7L, 3L, 3L));

        Page<AdminCourseDto> descending = list(PageRequest.of(0, 25, Sort.by(Sort.Direction.DESC, "numberOfUsers")));
        Page<AdminCourseDto> ascending = list(PageRequest.of(0, 25, Sort.by(Sort.Direction.ASC, "numberOfUsers")));

        assertEquals(List.of(2L, 3L, 1L), ids(descending));
        assertEquals(List.of(1L, 3L, 2L), ids(ascending));
    }

    @Test
    void sortingByNumberOfUsersPagesTheSortedList() {
        listReturns(List.of(course(1L, 100L), course(2L, 1L), course(3L, 50L)));
        when(userCourseRepository.countUsersByCourse()).thenReturn(rows(1L, 1L, 2L, 7L, 3L, 3L));

        Page<AdminCourseDto> secondPage = list(PageRequest.of(1, 2, Sort.by(Sort.Direction.DESC, "numberOfUsers")));

        assertEquals(List.of(1L), ids(secondPage));
        assertEquals(3L, secondPage.getTotalElements());
    }

    @Test
    void sortingByRecentUsersStillWorks() {
        listReturns(List.of(course(1L, 0L), course(2L, 0L), course(3L, 0L)));
        when(userCourseRepository.countUsersByCourse()).thenReturn(rows());
        when(userCourseRepository.countRecentUsersByCourse(any())).thenReturn(rows(1L, 9L, 2L, 1L, 3L, 5L));

        Page<AdminCourseDto> page = list(PageRequest.of(0, 25, Sort.by(Sort.Direction.DESC, "numberOfRecentUsers")));

        assertEquals(List.of(1L, 3L, 2L), ids(page));
    }
}
