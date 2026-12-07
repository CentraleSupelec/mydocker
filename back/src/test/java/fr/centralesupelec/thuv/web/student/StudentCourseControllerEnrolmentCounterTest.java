package fr.centralesupelec.thuv.web.student;

import fr.centralesupelec.thuv.mappers.UserCourseMapper;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.CourseStatus;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.security.MyUserDetails;
import fr.centralesupelec.thuv.storage.UserCoursesStorage;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;

/**
 * Joining and quitting a course only add or remove the student's enrolment. No counter stored on the
 * course is written: the number of users shown to the administration is counted from the enrolments.
 * The course repository is the only route to the course row from this controller, so it stays untouched.
 */
class StudentCourseControllerEnrolmentCounterTest {
    private static final long USER_ID = 7L;
    private static final long COURSE_ID = 42L;

    private final UserRepository userRepository = mock(UserRepository.class);
    private final UserCourseRepository userCourseRepository = mock(UserCourseRepository.class);
    private final CourseRepository courseRepository = mock(CourseRepository.class);
    private final UserCourseMapper userCourseMapper = mock(UserCourseMapper.class);
    private final UserCoursesStorage userCoursesStorage = mock(UserCoursesStorage.class);
    private final CourseController controller = new CourseController(
            userRepository, userCourseRepository, courseRepository, userCourseMapper, userCoursesStorage
    );

    private static Course readyCourse() {
        Course course = new Course();
        course.setId(COURSE_ID);
        course.setStatus(CourseStatus.READY);
        course.setLink("recetteLink");
        return course;
    }

    private static MyUserDetails principal() {
        Role role = mock(Role.class);
        when(role.getName()).thenReturn("ROLE_USER");
        return new MyUserDetails(List.of(role), "u@example.org", USER_ID, true);
    }

    @Test
    void joiningEnrolsTheStudentAndWritesNoCounter() {
        User user = mock(User.class);
        when(userRepository.getReferenceById(USER_ID)).thenReturn(user);
        Course course = readyCourse();
        when(user.addCourse(course)).thenReturn(true);

        controller.joinCourse(course, principal());

        verify(user).addCourse(course);
        verify(userRepository).save(user);
        verifyNoInteractions(courseRepository);
    }

    @Test
    void joiningAgainWritesNoCounterEither() {
        User user = mock(User.class);
        when(userRepository.getReferenceById(USER_ID)).thenReturn(user);
        Course course = readyCourse();
        when(user.addCourse(course)).thenReturn(false);

        controller.joinCourse(course, principal());

        verifyNoInteractions(courseRepository);
    }

    @Test
    void quittingRemovesTheEnrolmentAndWritesNoCounter() {
        User user = mock(User.class);
        when(userRepository.getReferenceById(USER_ID)).thenReturn(user);
        when(userRepository.saveAndFlush(user)).thenReturn(user);
        Course course = readyCourse();

        controller.quitCourse(course, principal());

        verify(user).removeCourse(course);
        verify(userRepository).saveAndFlush(user);
        verifyNoInteractions(courseRepository);
    }
}
