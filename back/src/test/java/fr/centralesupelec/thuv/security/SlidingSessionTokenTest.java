package fr.centralesupelec.thuv.security;

import com.auth0.jwt.JWT;
import com.auth0.jwt.JWTCreator;
import com.auth0.jwt.algorithms.Algorithm;
import com.auth0.jwt.interfaces.DecodedJWT;
import fr.centralesupelec.thuv.SecurityConfig;
import fr.centralesupelec.thuv.model.Course;
import fr.centralesupelec.thuv.model.CourseStatus;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.repository.CourseRepository;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import jakarta.servlet.FilterChain;
import jakarta.servlet.http.HttpServletResponse;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.mock.web.MockHttpServletRequest;
import org.springframework.mock.web.MockHttpServletResponse;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.core.userdetails.UsernameNotFoundException;
import org.springframework.security.web.context.SecurityContextRepository;
import org.springframework.test.util.ReflectionTestUtils;
import org.springframework.web.cors.CorsConfiguration;
import org.springframework.web.cors.CorsConfigurationSource;

import java.time.LocalDateTime;
import java.util.Date;
import java.util.List;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

/**
 * A session is the token. Every authenticated call of the page answers with a fresh token in the
 * response header {@code X-Refreshed-Token}, valid for a full lifetime from now, so a page that keeps
 * calling the server never reaches the end of its session. A call the filter does not authenticate
 * gets no token: an expired or forged token, a disabled or unknown account, no token at all.
 *
 * <p>No Spring context and no database: the real token provider and the real filter, the account
 * lookup is a mock.
 */
class SlidingSessionTokenTest {
    private static final String HEADER = "X-Refreshed-Token";
    private static final String SECRET = "sliding-session-test-secret-0123456789";
    private static final int LIFETIME_MS = 3_600_000;
    private static final long SECOND_MS = 1000L;
    private static final String OPEN_COURSE_UUID = "5a1d6c2e-0000-4000-8000-000000000001";

    private JwtTokenProvider tokenProvider;
    private UserDetailsService userDetailsService;
    private JwtAuthenticationFilter filter;

    @BeforeEach
    void setUp() {
        tokenProvider = new JwtTokenProvider(SECRET, LIFETIME_MS);
        userDetailsService = mock(UserDetailsService.class);
        useAccount(true);

        filter = new JwtAuthenticationFilter();
        ReflectionTestUtils.setField(filter, "tokenProvider", tokenProvider);
        ReflectionTestUtils.setField(filter, "userDetailsService", userDetailsService);
        ReflectionTestUtils.setField(filter, "securityContextRepository", mock(SecurityContextRepository.class));
        // A magic-link session renews only while its course's external access is open.
        Course open = new Course();
        open.setStatus(CourseStatus.READY);
        open.setExternalAccess(true);
        open.setExternalAccessExpirationDate(LocalDateTime.now().plusDays(1));
        CourseRepository courseRepository = mock(CourseRepository.class);
        when(courseRepository.findByUuid(UUID.fromString(OPEN_COURSE_UUID))).thenReturn(Optional.of(open));
        ReflectionTestUtils.setField(filter, "courseRepository", courseRepository);
    }

    @AfterEach
    void tearDown() {
        SecurityContextHolder.clearContext();
    }

    private void useAccount(boolean enabled) {
        Role user = new Role();
        user.setName("ROLE_USER");
        when(userDetailsService.loadUserByUsername("someone"))
                .thenReturn(new MyUserDetails(List.of(user), "someone@example.org", 1L, enabled));
    }

    private static String signedToken(String secret, long issuedAgoMs, long expiresInMs, String origin) {
        long now = System.currentTimeMillis();
        JWTCreator.Builder builder = JWT.create()
                .withIssuer("thuv")
                .withIssuedAt(new Date(now - issuedAgoMs))
                .withExpiresAt(new Date(now + expiresInMs))
                .withSubject("someone")
                .withClaim("email", "someone@example.org");
        if (origin != null) {
            builder.withClaim("origin", origin);
        }
        if (TokenOrigin.MAGIC_LINK.toString().equals(origin)) {
            builder.withClaim("courseUuid", OPEN_COURSE_UUID);
        }
        return builder.sign(Algorithm.HMAC256(secret));
    }

    private static String validToken(long issuedAgoMs, long expiresInMs, String origin) {
        return signedToken(SECRET, issuedAgoMs, expiresInMs, origin);
    }

    private MockHttpServletResponse call(String token) throws Exception {
        MockHttpServletRequest request = new MockHttpServletRequest();
        if (token != null) {
            request.addHeader("Authorization", "Bearer " + token);
        }
        MockHttpServletResponse response = new MockHttpServletResponse();
        filter.doFilter(request, response, mock(FilterChain.class));
        return response;
    }

    @Test
    void aCallLateInTheLifetimeAnswersWithATokenValidForAFullLifetime() throws Exception {
        // 3500 s into a 3600 s session: 100 s left. Without a fresh token the page is refused soon.
        String old = validToken(3_500 * SECOND_MS, 100 * SECOND_MS, TokenOrigin.CAS.toString());

        String fresh = call(old).getHeader(HEADER);

        assertNotNull(fresh, "an authenticated call must answer with a fresh token in " + HEADER);
        assertTrue(tokenProvider.validateToken(fresh), "the fresh token must verify with the same secret");
        long expiresInMs = JWT.decode(fresh).getExpiresAt().getTime() - System.currentTimeMillis();
        assertTrue(expiresInMs > LIFETIME_MS - 10 * SECOND_MS,
                "the fresh token must run a full lifetime from now, expires in " + expiresInMs + " ms");
        assertTrue(expiresInMs <= LIFETIME_MS + 10 * SECOND_MS, "but not longer, expires in " + expiresInMs + " ms");
    }

    @Test
    void theFreshTokenKeepsTheSubjectTheEmailAndTheOriginOfTheOldOne() throws Exception {
        for (TokenOrigin origin : TokenOrigin.values()) {
            String fresh = call(validToken(60 * SECOND_MS, 60 * SECOND_MS, origin.toString())).getHeader(HEADER);

            assertNotNull(fresh, "no fresh token for origin " + origin);
            DecodedJWT decoded = JWT.decode(fresh);
            assertEquals("someone", decoded.getSubject());
            assertEquals("someone@example.org", decoded.getClaim("email").asString());
            assertEquals(origin.toString(), decoded.getClaim("origin").asString(),
                    "a renewal must never change who issued the session (it decides administrator rights)");
        }
    }

    @Test
    void thereIsNoMaximumSessionLength() throws Exception {
        // Issued 30 days ago and still valid: renewal looks at the validity, never at the age.
        String old = validToken(30L * 24 * 3600 * SECOND_MS, 60 * SECOND_MS, TokenOrigin.OIDC.toString());

        assertNotNull(call(old).getHeader(HEADER));
    }

    @Test
    void theFreshTokenIsOnTheResponseBeforeTheControllerRuns() throws Exception {
        // A controller may commit the response; a header added after the chain would be lost.
        AtomicReference<String> seenByTheController = new AtomicReference<>();
        FilterChain controller = (req, res) -> seenByTheController.set(((HttpServletResponse) res).getHeader(HEADER));
        MockHttpServletRequest request = new MockHttpServletRequest();
        request.addHeader("Authorization", "Bearer " + validToken(60 * SECOND_MS, 60 * SECOND_MS, "CAS"));

        filter.doFilter(request, new MockHttpServletResponse(), controller);

        assertNotNull(seenByTheController.get(), HEADER + " must be set before the filter chain continues");
    }

    @Test
    void noTokenNoFreshToken() throws Exception {
        assertNull(call(null).getHeader(HEADER));
    }

    @Test
    void anExpiredTokenIsNotRenewed() throws Exception {
        String expired = validToken(7_200 * SECOND_MS, -10 * SECOND_MS, TokenOrigin.CAS.toString());

        MockHttpServletResponse response = call(expired);

        assertNull(response.getHeader(HEADER), "an expired session must stay expired");
        assertNull(SecurityContextHolder.getContext().getAuthentication(), "and stay anonymous, so the answer is 401");
    }

    @Test
    void aTokenSignedWithAnotherSecretIsNotRenewed() throws Exception {
        String forged = signedToken("another-secret-0123456789-0123456789", 60 * SECOND_MS, 60 * SECOND_MS, "CAS");

        assertNull(call(forged).getHeader(HEADER));
    }

    @Test
    void aTokenWithoutAnOriginIsNotRenewed() throws Exception {
        // Such a token grants no administrator authority; a renewal must not hand it a recognised origin.
        assertNull(call(validToken(60 * SECOND_MS, 60 * SECOND_MS, null)).getHeader(HEADER));
    }

    @Test
    void aTokenWithAnUnrecognisedOriginIsNotRenewed() throws Exception {
        assertNull(call(validToken(60 * SECOND_MS, 60 * SECOND_MS, "SOMETHING_ELSE")).getHeader(HEADER));
    }

    @Test
    void aDisabledAccountIsNotRenewed() throws Exception {
        useAccount(false);

        MockHttpServletResponse response = call(validToken(60 * SECOND_MS, 60 * SECOND_MS, "CAS"));

        assertEquals(HttpServletResponse.SC_FORBIDDEN, response.getStatus());
        assertNull(response.getHeader(HEADER));
    }

    @Test
    void anUnknownAccountIsNotRenewed() throws Exception {
        when(userDetailsService.loadUserByUsername("someone")).thenThrow(new UsernameNotFoundException("gone"));

        assertNull(call(validToken(60 * SECOND_MS, 60 * SECOND_MS, "CAS")).getHeader(HEADER));
    }

    @Test
    void theBrowserIsAllowedToReadTheFreshTokenFromAnotherOrigin() {
        CorsConfigurationSource source = ReflectionTestUtils.invokeMethod(new SecurityConfig(), "corsConfigurationSource");
        assertNotNull(source);
        CorsConfiguration cors = source.getCorsConfiguration(new MockHttpServletRequest("GET", "/courses/active"));

        assertNotNull(cors);
        List<String> exposed = cors.getExposedHeaders();
        assertTrue(exposed != null && exposed.stream().anyMatch(HEADER::equalsIgnoreCase),
                HEADER + " must be listed in Access-Control-Expose-Headers, exposed headers are " + exposed);
    }
}
