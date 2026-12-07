package fr.centralesupelec.thuv.security;

import com.auth0.jwt.JWT;
import com.auth0.jwt.JWTCreator;
import com.auth0.jwt.algorithms.Algorithm;
import fr.centralesupelec.thuv.activity_logging.services.ActivityLogger;
import fr.centralesupelec.thuv.mail.EmailService;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.CourseStatus;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.repository.UserCourseRepository;
import fr.centralesupelec.thuv.security.controllers.MagicLinkController;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import jakarta.servlet.FilterChain;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.ResponseEntity;
import org.springframework.mock.web.MockHttpServletRequest;
import org.springframework.mock.web.MockHttpServletResponse;
import org.springframework.security.authentication.ott.OneTimeToken;
import org.springframework.security.authentication.ott.OneTimeTokenAuthenticationToken;
import org.springframework.security.authentication.ott.OneTimeTokenService;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.web.context.SecurityContextRepository;
import org.springframework.test.util.ReflectionTestUtils;

import java.time.LocalDateTime;
import java.util.Date;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * A guest signed in by magic link keeps renewing only while the course's external access is still
 * open. The session token names the course it was opened for (claim {@code courseUuid}, set at the
 * magic-link sign-in and kept by every renewal); each renewal re-checks that course with the
 * condition MagicLinkController applies when it issues and consumes a link: deleted, external
 * access off, or expiry date past means closed. Closed: no authentication and no fresh token, so
 * the answer is 401.
 *
 * <p>No Spring context and no database: the real token provider and filter, mocked lookups.
 */
class MagicLinkRenewalTest {
    private static final String HEADER = "X-Refreshed-Token";
    private static final String CLAIM = "courseUuid";
    private static final String SECRET = "magic-link-renewal-test-secret-0123456789";
    private static final int LIFETIME_MS = 3_600_000;
    private static final String COURSE_UUID = "3f0c9a7e-0000-4000-8000-000000000003";

    private JwtTokenProvider tokenProvider;
    private CourseRepository courseRepository;
    private JwtAuthenticationFilter filter;

    @BeforeEach
    void setUp() {
        tokenProvider = new JwtTokenProvider(SECRET, LIFETIME_MS);
        courseRepository = mock(CourseRepository.class);
        UserDetailsService userDetailsService = mock(UserDetailsService.class);
        Role user = new Role();
        user.setName("ROLE_USER");
        when(userDetailsService.loadUserByUsername("guest@example.org"))
                .thenReturn(new MyUserDetails(List.of(user), "guest@example.org", 5L, true));

        filter = new JwtAuthenticationFilter();
        ReflectionTestUtils.setField(filter, "tokenProvider", tokenProvider);
        ReflectionTestUtils.setField(filter, "userDetailsService", userDetailsService);
        ReflectionTestUtils.setField(filter, "securityContextRepository", mock(SecurityContextRepository.class));
        ReflectionTestUtils.setField(filter, "courseRepository", courseRepository);
    }

    @AfterEach
    void tearDown() {
        SecurityContextHolder.clearContext();
    }

    private static Course course(CourseStatus status, boolean externalAccess, LocalDateTime expiresAt) {
        Course course = new Course();
        course.setId(42L);
        course.setStatus(status);
        course.setExternalAccess(externalAccess);
        course.setExternalAccessExpirationDate(expiresAt);
        return course;
    }

    private static Course openCourse() {
        return course(CourseStatus.READY, true, LocalDateTime.now().plusDays(1));
    }

    private void courseIs(Course course) {
        when(courseRepository.findByUuid(UUID.fromString(COURSE_UUID))).thenReturn(Optional.ofNullable(course));
    }

    /** A valid magic-link session token; {@code courseUuid} null leaves the claim out. */
    private static String magicLinkToken(String courseUuid) {
        JWTCreator.Builder builder = JWT.create()
                .withIssuer("thuv")
                .withIssuedAt(new Date(System.currentTimeMillis() - 60_000))
                .withExpiresAt(new Date(System.currentTimeMillis() + 600_000))
                .withSubject("guest@example.org")
                .withClaim("email", "guest@example.org")
                .withClaim("origin", TokenOrigin.MAGIC_LINK.toString());
        if (courseUuid != null) {
            builder.withClaim(CLAIM, courseUuid);
        }
        return builder.sign(Algorithm.HMAC256(SECRET));
    }

    private MockHttpServletResponse call(String token) throws Exception {
        SecurityContextHolder.clearContext();
        MockHttpServletRequest request = new MockHttpServletRequest();
        request.addHeader("Authorization", "Bearer " + token);
        MockHttpServletResponse response = new MockHttpServletResponse();
        filter.doFilter(request, response, mock(FilterChain.class));
        return response;
    }

    private void assertRefused(MockHttpServletResponse response, String what) {
        assertNull(SecurityContextHolder.getContext().getAuthentication(),
                what + ": the guest must stay anonymous, so the entry point answers 401");
        assertNull(response.getHeader(HEADER), what + ": the guest must get no fresh token");
    }

    @Test
    void anOpenCourseKeepsRenewingAndTheFreshTokenKeepsItsCourse() throws Exception {
        courseIs(openCourse());

        MockHttpServletResponse response = call(magicLinkToken(COURSE_UUID));

        assertNotNull(SecurityContextHolder.getContext().getAuthentication(), "external access open: authenticated");
        String fresh = response.getHeader(HEADER);
        assertNotNull(fresh, "external access open: renewed");
        assertEquals(COURSE_UUID, JWT.decode(fresh).getClaim(CLAIM).asString(),
                "the fresh token must name the course too, or the next renewal cannot check it");
    }

    @Test
    void externalAccessTurnedOffIsRefused() throws Exception {
        courseIs(course(CourseStatus.READY, false, LocalDateTime.now().plusDays(1)));

        assertRefused(call(magicLinkToken(COURSE_UUID)), "external access turned off");
    }

    @Test
    void externalAccessDatePastIsRefused() throws Exception {
        courseIs(course(CourseStatus.READY, true, LocalDateTime.now().minusMinutes(1)));

        assertRefused(call(magicLinkToken(COURSE_UUID)), "external access date past");
    }

    @Test
    void aDeletedCourseIsRefused() throws Exception {
        courseIs(course(CourseStatus.DELETED, true, LocalDateTime.now().plusDays(1)));

        assertRefused(call(magicLinkToken(COURSE_UUID)), "course deleted");
    }

    @Test
    void aCourseThatNoLongerExistsIsRefused() throws Exception {
        courseIs(null);

        assertRefused(call(magicLinkToken(COURSE_UUID)), "course gone");
    }

    @Test
    void aMagicLinkTokenNamingNoCourseIsRefused() throws Exception {
        // Issued before the course was carried in the token: nothing to re-check, so it fails closed.
        courseIs(openCourse());

        assertRefused(call(magicLinkToken(null)), "magic-link token without a course");
    }

    @Test
    void theMagicLinkSignInIssuesATokenNamingTheCourse() {
        CourseRepository courses = mock(CourseRepository.class);
        Course course = openCourse();
        when(courses.findByUuid(UUID.fromString(COURSE_UUID))).thenReturn(Optional.of(course));
        UserCourseRepository userCourses = mock(UserCourseRepository.class);
        when(userCourses.findByUserIdAndCourseId(anyLong(), anyLong())).thenReturn(Optional.empty());
        OneTimeTokenService oneTimeTokens = mock(OneTimeTokenService.class);
        OneTimeToken consumed = mock(OneTimeToken.class);
        when(consumed.getUsername()).thenReturn("guest@example.org/" + COURSE_UUID);
        when(oneTimeTokens.consume(any(OneTimeTokenAuthenticationToken.class))).thenReturn(consumed);
        MyUserDetailsService users = mock(MyUserDetailsService.class);
        User guest = new User();
        guest.setId(5L);
        guest.setUsername("guest@example.org");
        guest.setEmail("guest@example.org");
        when(users.findOrCreateMagicLinkUser(anyString())).thenReturn(guest);
        MagicLinkController controller = new MagicLinkController(
                tokenProvider, users, mock(ActivityLogger.class), mock(EmailService.class),
                courses, userCourses, oneTimeTokens
        );

        ResponseEntity<?> answer = controller.magicLogin(Map.of("token", "a-valid-token"));

        assertEquals(200, answer.getStatusCode().value());
        String token = (String) ((Map<?, ?>) answer.getBody()).get("token");
        assertNotNull(token);
        assertEquals(COURSE_UUID, JWT.decode(token).getClaim(CLAIM).asString(),
                "the session token must name the course the magic link opened");
    }
}
