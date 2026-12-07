package fr.centralesupelec.thuv.security;

import com.auth0.jwt.JWT;
import com.auth0.jwt.algorithms.Algorithm;
import fr.centralesupelec.thuv.model.Role;
import fr.centralesupelec.thuv.model.User;
import fr.centralesupelec.thuv.repository.RoleRepository;
import fr.centralesupelec.thuv.repository.UserRepository;
import fr.centralesupelec.thuv.security.controllers.LogoutController;
import fr.centralesupelec.thuv.security.dtos.TokenOrigin;
import jakarta.servlet.FilterChain;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.ResponseEntity;
import org.springframework.mock.web.MockHttpServletRequest;
import org.springframework.mock.web.MockHttpServletResponse;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.security.core.userdetails.UserDetailsService;
import org.springframework.security.web.context.SecurityContextRepository;
import org.springframework.test.util.ReflectionTestUtils;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestMapping;

import java.lang.reflect.Method;
import java.time.Instant;
import java.util.Date;
import java.util.List;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

/**
 * Signing out ends the session on the server. POST /auth/logout records the instant on the
 * signed-in account; from then on the filter refuses every token of that account issued at or
 * before that instant, in every tab and on every device: no authentication and no fresh token, so
 * the answer is 401. The JWT carries its issue time in whole seconds, so a token issued in the
 * second of the sign-out is refused too.
 *
 * <p>No Spring context and no database: the real token provider and filter, mocked lookups.
 */
class SignOutRevokesTokensTest {
    private static final String HEADER = "X-Refreshed-Token";
    private static final String SECRET = "sign-out-test-secret-0123456789-0123456789";
    private static final int LIFETIME_MS = 3_600_000;

    private UserDetailsService userDetailsService;
    private JwtAuthenticationFilter filter;

    @BeforeEach
    void setUp() {
        userDetailsService = mock(UserDetailsService.class);
        signedOutAt(null);

        filter = new JwtAuthenticationFilter();
        ReflectionTestUtils.setField(filter, "tokenProvider", new JwtTokenProvider(SECRET, LIFETIME_MS));
        ReflectionTestUtils.setField(filter, "userDetailsService", userDetailsService);
        ReflectionTestUtils.setField(filter, "securityContextRepository", mock(SecurityContextRepository.class));
    }

    @AfterEach
    void tearDown() {
        SecurityContextHolder.clearContext();
    }

    /** The account as the lookup returns it: signed out at {@code instant}, or never when null. */
    private void signedOutAt(Instant instant) {
        Role user = new Role();
        user.setName("ROLE_USER");
        when(userDetailsService.loadUserByUsername("someone"))
                .thenReturn(new MyUserDetails(List.of(user), "someone", 1L, true, instant));
    }

    private static long nowSecond() {
        return Instant.now().getEpochSecond();
    }

    /** A valid token of the account, issued at the start of the given second, as the JWT carries it. */
    private static String tokenIssuedAt(long epochSecond) {
        return JWT.create()
                .withIssuer("thuv")
                .withIssuedAt(Date.from(Instant.ofEpochSecond(epochSecond)))
                .withExpiresAt(new Date(System.currentTimeMillis() + 600_000))
                .withSubject("someone")
                .withClaim("email", "someone@example.org")
                .withClaim("origin", TokenOrigin.CAS.toString())
                .sign(Algorithm.HMAC256(SECRET));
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
                what + " must stay anonymous, so the entry point answers 401");
        assertNull(response.getHeader(HEADER), what + " must get no fresh token");
    }

    @Test
    void aTokenIssuedBeforeTheSignOutIsRefused() throws Exception {
        long now = nowSecond();
        signedOutAt(Instant.ofEpochSecond(now));

        assertRefused(call(tokenIssuedAt(now - 60)), "a token issued a minute before the sign-out");
    }

    @Test
    void aTokenIssuedInTheSecondOfTheSignOutIsRefused() throws Exception {
        long second = nowSecond() - 10;

        signedOutAt(Instant.ofEpochSecond(second));
        assertRefused(call(tokenIssuedAt(second)), "a token issued at the very instant of the sign-out");

        signedOutAt(Instant.ofEpochSecond(second).plusMillis(900));
        assertRefused(call(tokenIssuedAt(second)), "a token issued in the second of the sign-out");
    }

    @Test
    void onlyTokensIssuedAfterTheSignOutAreAccepted() throws Exception {
        long second = nowSecond() - 10;
        signedOutAt(Instant.ofEpochSecond(second).plusMillis(400));

        assertRefused(call(tokenIssuedAt(second - 5)), "a token issued before the sign-out");

        MockHttpServletResponse response = call(tokenIssuedAt(second + 1));
        assertNotNull(SecurityContextHolder.getContext().getAuthentication(),
                "a token issued after the sign-out (a new sign-in) must authenticate");
        assertNotNull(response.getHeader(HEADER), "and keep renewing");
    }

    @Test
    void theTokenRenewedOnTheSignOutCallIsRefusedAfterwards() throws Exception {
        // The sign-out call itself is authenticated, so it answers with a fresh token, issued in
        // the second of the sign-out. That token must not outlive the sign-out.
        String renewed = call(tokenIssuedAt(nowSecond() - 60)).getHeader(HEADER);
        assertNotNull(renewed, "precondition: the call before the sign-out is renewed");

        signedOutAt(Instant.now());

        assertRefused(call(renewed), "the token renewed on the sign-out call");
    }

    @Test
    void signingOutRecordsTheInstantOnTheSignedInAccount() {
        UserRepository userRepository = mock(UserRepository.class);
        User user = new User();
        user.setId(1L);
        user.setUsername("someone");
        when(userRepository.findById(1L)).thenReturn(Optional.of(user));
        LogoutController controller = new LogoutController(userRepository);

        Instant before = Instant.now();
        ResponseEntity<Void> answer = controller.logout(new MyUserDetails(List.of(), "someone", 1L, true));
        Instant after = Instant.now();

        assertEquals(204, answer.getStatusCode().value());
        assertNotNull(user.getTokensValidAfter(), "the sign-out must be recorded on the account");
        assertFalse(user.getTokensValidAfter().isBefore(before), "recorded at the sign-out, not earlier");
        assertFalse(user.getTokensValidAfter().isAfter(after), "recorded at the sign-out, not later");
        verify(userRepository).save(user);
    }

    @Test
    void theSignOutIsPostOnAuthLogout() throws Exception {
        // Shared value with the front half: POST auth/logout, answered 204.
        RequestMapping onClass = LogoutController.class.getAnnotation(RequestMapping.class);
        String prefix = onClass == null || onClass.value().length == 0 ? "" : onClass.value()[0];
        Method logout = LogoutController.class.getMethod("logout", MyUserDetails.class);
        PostMapping post = logout.getAnnotation(PostMapping.class);

        assertNotNull(post, "logout must answer POST");
        String path = post.value().length > 0 ? post.value()[0] : post.path().length > 0 ? post.path()[0] : "";
        assertEquals("/auth/logout", prefix + path);
    }

    @Test
    void theAccountLookupCarriesTheSignOutInstant() {
        Instant signedOut = Instant.parse("2026-11-20T10:15:30.250Z");
        User user = new User();
        user.setId(1L);
        user.setUsername("someone");
        user.setEnabled(true);
        user.setTokensValidAfter(signedOut);
        UserRepository userRepository = mock(UserRepository.class);
        when(userRepository.findByUsername("someone")).thenReturn(Optional.of(user));

        MyUserDetails details = (MyUserDetails) new MyUserDetailsService(userRepository, mock(RoleRepository.class))
                .loadUserByUsername("someone");

        assertEquals(signedOut, details.getTokensValidAfter());
        assertTrue(details.isEnabled());
    }
}
